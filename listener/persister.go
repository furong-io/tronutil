package listener

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Persister interface {
	SaveNextHeight(ctx context.Context, h int64) error
	// LoadNextHeight 加载 next_height, 返回值 exists 表示高度是否存在 (首次加载时 height 不存在)
	LoadNextHeight(ctx context.Context) (height int64, exists bool, err error)
}

type FilePersister struct {
	path string
}

type FilePersisterOptions struct {
	Path string
}

func NewFilePersister(opts *FilePersisterOptions) Persister {
	return &FilePersister{
		path: opts.Path,
	}
}

// LoadNextHeight 从 path 读取并解析 next_height,
// 当 path 不存在或 path 为空 视为高度不存在而不是错误
func (f *FilePersister) LoadNextHeight(ctx context.Context) (int64, bool, error) {
	data, err := os.ReadFile(f.path)
	if os.IsNotExist(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read file: %w", err)
	}

	if strings.TrimSpace(string(data)) == "" {
		// 将空文件视为高度不存在，而不是错误
		return 0, false, nil
	}

	height, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("parse content: %w", err)
	}
	return height, true, nil
}

// SaveNextHeight implements [Persister].
func (f *FilePersister) SaveNextHeight(ctx context.Context, h int64) error {
	data := []byte(strconv.FormatInt(h, 10))

	// 1. 在同一个目录下创建临时文件
	dir := filepath.Dir(f.path)
	tmpFile, err := os.CreateTemp(dir, "next_height_tmp_*")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath) // 确保异常时清理

	// 2. 写入数据
	if _, err := tmpFile.Write(data); err != nil {
		tmpFile.Close()
		return err
	}

	// 3. 强制刷盘（防止掉电丢失）
	if err := tmpFile.Sync(); err != nil {
		tmpFile.Close()
		return err
	}
	tmpFile.Close()

	// 4. 原子替换原有文件
	return os.Rename(tmpPath, f.path)
}
