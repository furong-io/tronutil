package listener

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v7"
	"github.com/fbsobreira/gotron-sdk/pkg/client"
	"github.com/fbsobreira/gotron-sdk/pkg/proto/api"
)

const (
	// maxBatchGetBlockSize
	maxBatchGetBlockSize = 100
	// blockProducedSpeed 波场网络出块速度
	blockProducedSpeed = 3 * time.Second
)

type HandleBlockFunc func(ctx context.Context, b *api.BlockExtention)

type Listener struct {
	logger *slog.Logger

	client *client.GrpcClient

	// done 监听器已结束
	done chan struct{}
	// runtimeCtx 运行时上下文，供 run 函数使用
	// 由 Start 传递的上下文派生而来
	runtimeCtx context.Context
	cancel     context.CancelFunc

	// nextHeight 表示期待的下一个需要处理的区块的高度，
	// 这代表 next_height 之前的区块已全部处理完成
	nextHeight int64
	// next_height 的更新时间
	updatedAt time.Time
	// 监听器了解到的最新区块高度
	nowHeight int64
	// stateLock 保护上面三个变量,
	// 仅在内部写入加 write lock, 在外部读取加 read lock
	// 内部读取不加锁，因为没有并发
	stateLock sync.RWMutex

	persister Persister

	handlers []HandleBlockFunc

	// timeout 指示一个 tick 最大处理时间
	timeout time.Duration
}

type Option func(l *Listener)

func WithLogger(logger *slog.Logger) Option {
	return func(l *Listener) {
		l.logger = logger
	}
}

func WithClient(c *client.GrpcClient) Option {
	return func(l *Listener) {
		l.client = c
	}
}

func WithPersister(p Persister) Option {
	return func(l *Listener) {
		l.persister = p
	}
}

func WithTimeout(t time.Duration) Option {
	return func(l *Listener) {
		l.timeout = t
	}
}

func New(opts ...Option) *Listener {
	l := &Listener{
		logger:  slog.Default(),
		done:    make(chan struct{}),
		timeout: 1 * time.Minute,
	}

	for _, opt := range opts {
		opt(l)
	}

	l.logger = l.logger.With(slog.String("component", "tron_listener"))
	return l
}

func (l *Listener) Start(ctx context.Context) error {
	// 获取初始高度
	height, local, err := l.getInitialHeight(ctx)
	if err != nil {
		return fmt.Errorf("get initial height: %w", err)
	}

	l.stateLock.Lock()
	l.nextHeight = height
	l.stateLock.Unlock()

	l.logger.InfoContext(
		ctx, "[TronListener] started",
		slog.Int64("height", height),
		slog.Bool("local", local),
	)

	ctx, cancel := context.WithCancel(ctx)
	l.runtimeCtx = ctx
	l.cancel = cancel

	go l.run()
	return nil
}

// getInitialHeight 从 persister 加载 next_height 或者使用最新区块高度作为 next_height
func (l *Listener) getInitialHeight(ctx context.Context) (height int64, local bool, err error) {
	if l.persister != nil {
		height, ok, err := l.persister.LoadNextHeight(ctx)
		if err != nil {
			return 0, false, err
		}
		if ok {
			return height, true, nil
		}
	}

	height, err = l.getNowHeight(ctx)
	if err != nil {
		return 0, false, err
	}

	return height, false, nil
}

func (l *Listener) getNowHeight(ctx context.Context) (int64, error) {
	block, err := l.client.GetNowBlockCtx(ctx)
	if err != nil {
		return 0, err
	}

	return blockHeight(block), nil
}

func (l *Listener) run() {
	ticker := time.Tick(blockProducedSpeed)
	defer close(l.done)

	for {
		select {
		case <-l.runtimeCtx.Done():
			return
		case <-ticker:
			l.tick(l.runtimeCtx)
		}
	}
}

func (l *Listener) tick(ctx context.Context) {
	if l.timeout != 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, l.timeout)
		defer cancel()
	}

	nowBlock, err := l.client.GetNowBlockCtx(ctx)
	if err != nil {
		l.logger.WarnContext(
			ctx, "failed to fetch now block",
			slog.Any("reason", err),
		)
		return
	}

	nowHeight := blockHeight(nowBlock)
	if nowHeight <= 0 {
		l.logger.WarnContext(
			ctx, "now block height invalid",
			slog.Int64("value", nowHeight),
		)
		return
	}
	l.stateLock.Lock()
	l.nowHeight = nowHeight
	l.stateLock.Unlock()

	// 最新区块高度就是我们的 next_height,
	// 直接处理这个区块
	if l.nowHeight == l.nextHeight {
		l.processBlocks(ctx, nowBlock)
		return
	}

	// 如果 next_height 在 now_height 之后
	// 表示 now_block 已被处理，直接跳过
	if l.nextHeight > l.nowHeight {
		return
	}

	// next_height 已落后于 now_height (next_height < now_height),
	// 表示 listener 已落后。批量获取并处理 [期待高度 (next_height), 最新区块高度 (now_height)] 内的所有区块
	l.logger.WarnContext(
		ctx, "listener is behind",
		"next", l.nextHeight,
		"now", l.nowHeight,
		"lag", l.nowHeight-l.nextHeight,
	)

	var (
		begin = l.nextHeight
		end   = l.nowHeight + 1
	)

	for begin < end {
		if !l.Running() {
			return
		}

		var (
			left  = begin
			right = min(end, left+maxBatchGetBlockSize)
		)

		op := func() (*api.BlockListExtention, error) {
			blockList, err := l.client.GetBlockByLimitNextCtx(ctx, left, right)
			return blockList, err
		}
		blockList, err := backoff.Retry(
			ctx, op,
			backoff.WithBackOff(backoff.NewExponentialBackOff()),
		)
		if err != nil || len(blockList.Block) == 0 {
			l.logger.WarnContext(
				ctx, "failed to fetch block list",
				slog.Int64("left", left),
				slog.Int64("right", right),
				slog.Any("reason", err),
			)
			continue
		}

		blocks := blockList.GetBlock()
		sortBlocks(blocks)
		l.processBlocks(ctx, blocks...)
		begin = l.nextHeight
	}

	l.logger.InfoContext(
		ctx, "listener caught up",
		"now", l.nowHeight,
		"next", l.nextHeight,
	)
}

func (l *Listener) processBlocks(ctx context.Context, blocks ...*api.BlockExtention) {
	// 确保输入的 blocks 按照高度升序排序
	sortBlocks(blocks)

	for _, block := range blocks {
		if !l.Running() {
			break
		}

		curHeight := blockHeight(block)
		if curHeight != l.nextHeight {
			// 当前区块高度与 next_height 不匹配
			l.logger.ErrorContext(
				ctx, "current block height is mismatch with next_height",
				slog.Int64("current", curHeight),
				slog.Int64("next", l.nextHeight),
			)
			break
		}

		// 在真正处理区块前，更新并持久化 next_height
		// 避免因断电，重启等原因导致统一区块被重复处理
		// 但是可能导致磁盘中的 next_height 的前一个区块被跳过处理
		l.stateLock.Lock()
		l.nextHeight++
		l.updatedAt = time.Now()
		l.stateLock.Unlock()
		l.trySaveNextHeight(ctx)

		l.processBlock(ctx, block)
	}
}

// processBlock 依次调用已注册 handler 处理区块，
// 注意: 这个函数只能由 processBlocks 调用，否则 next_height 等状态不会被更新
func (l *Listener) processBlock(ctx context.Context, b *api.BlockExtention) {
	for _, h := range l.handlers {
		h(ctx, b)
	}
}

func (l *Listener) trySaveNextHeight(ctx context.Context) {
	if l.persister == nil {
		return
	}

	err := l.persister.SaveNextHeight(ctx, l.nextHeight)
	if err != nil {
		l.logger.ErrorContext(
			ctx, "failed to save next_height",
			slog.Int64("next", l.nextHeight),
			slog.Any("reason", err),
		)
	}
}

func (l *Listener) Close(ctx context.Context) error {
	if !l.Running() {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	l.cancel()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.done:
		return nil
	}
}

func (l *Listener) AddBlockHandler(h HandleBlockFunc) {
	l.handlers = append(l.handlers, h)
}

func (l *Listener) ResetBlockHandlers() {
	l.handlers = nil
}

// Running 返回当前运行状态
func (l *Listener) Running() bool {
	select {
	case <-l.done:
		return false
	case <-l.runtimeCtx.Done():
		return false
	default:
		return true
	}
}

type State struct {
	NowHeight  int64
	NextHeight int64
	UpdatedAt  time.Time
}

func (l *Listener) State() *State {
	l.stateLock.RLock()
	defer l.stateLock.RUnlock()

	return &State{
		NowHeight:  l.nowHeight,
		NextHeight: l.nextHeight,
		UpdatedAt:  l.updatedAt,
	}
}

func blockHeight(block *api.BlockExtention) int64 {
	return block.GetBlockHeader().GetRawData().GetNumber()
}

// sortBlocks 将 blocks 按高度升序排序
func sortBlocks(blocks []*api.BlockExtention) {
	slices.SortFunc(blocks, func(a, b *api.BlockExtention) int {
		return int(blockHeight(a) - blockHeight(b))
	})
}
