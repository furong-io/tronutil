package contract

import (
	"errors"
	"fmt"

	"github.com/fbsobreira/gotron-sdk/pkg/client/transaction"
	"github.com/fbsobreira/gotron-sdk/pkg/proto/core"
	"google.golang.org/protobuf/proto"
)

var (
	ErrEmptyContract = errors.New("empty contract")
)

// ParseContractParameter 解析并返回 Contract Parameter
// 返回值为 proto.Message 接口，调用方需要自己根据合约类型断言为具体的类型
func ParseContractParameter(contract *core.Transaction_Contract) (proto.Message, error) {
	if contract == nil {
		return nil, ErrEmptyContract
	}

	contractType := contract.GetType()
	var dst proto.Message

	switch contractType {
	case core.Transaction_Contract_TransferContract: // trx transfer
		dst = new(core.TransferContract)
	case core.Transaction_Contract_TriggerSmartContract: // 触发智能合约
		dst = new(core.TriggerSmartContract)
	default:
		return nil, fmt.Errorf("unsupported contract type: %s", contractType)
	}

	err := contract.GetParameter().UnmarshalTo(dst)
	if err != nil {
		return nil, fmt.Errorf("unmarshal contract parameter(%s): %w", contractType, err)
	}
	return dst, nil
}

// ExtractContract 安全的从交易中提取 Contract
func ExtractContract(tx *core.Transaction) (*core.Transaction_Contract, error) {
	if tx == nil {
		return nil, transaction.ErrNilTransaction
	}
	if tx.GetRawData() == nil {
		return nil, transaction.ErrNilRawData
	}
	if len(tx.GetRawData().GetContract()) == 0 {
		return nil, transaction.ErrNoContracts
	}
	return tx.GetRawData().GetContract()[0], nil
}
