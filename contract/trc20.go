package contract

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/fbsobreira/gotron-sdk/pkg/address"
)

var (
	ErrDataTooShort = errors.New("data too short")
)

// trc20ABIJSON 是标准 TRC20/ERC20 的 ABI，后续要支持 approve/transferFrom 等方法的解析时，
// 直接用 trc20ABI.Methods["approve"] 之类的查询即可，不用再改这段 JSON
const trc20ABIJSON = `[
	{"constant":true,"inputs":[],"name":"name","outputs":[{"name":"","type":"string"}],"payable":false,"stateMutability":"view","type":"function"},
	{"constant":true,"inputs":[],"name":"symbol","outputs":[{"name":"","type":"string"}],"payable":false,"stateMutability":"view","type":"function"},
	{"constant":true,"inputs":[],"name":"decimals","outputs":[{"name":"","type":"uint8"}],"payable":false,"stateMutability":"view","type":"function"},
	{"constant":true,"inputs":[],"name":"totalSupply","outputs":[{"name":"","type":"uint256"}],"payable":false,"stateMutability":"view","type":"function"},
	{"constant":true,"inputs":[{"name":"_owner","type":"address"}],"name":"balanceOf","outputs":[{"name":"balance","type":"uint256"}],"payable":false,"stateMutability":"view","type":"function"},
	{"constant":false,"inputs":[{"name":"_to","type":"address"},{"name":"_value","type":"uint256"}],"name":"transfer","outputs":[{"name":"","type":"bool"}],"payable":false,"stateMutability":"nonpayable","type":"function"},
	{"constant":false,"inputs":[{"name":"_from","type":"address"},{"name":"_to","type":"address"},{"name":"_value","type":"uint256"}],"name":"transferFrom","outputs":[{"name":"","type":"bool"}],"payable":false,"stateMutability":"nonpayable","type":"function"},
	{"constant":false,"inputs":[{"name":"_spender","type":"address"},{"name":"_value","type":"uint256"}],"name":"approve","outputs":[{"name":"","type":"bool"}],"payable":false,"stateMutability":"nonpayable","type":"function"},
	{"constant":true,"inputs":[{"name":"_owner","type":"address"},{"name":"_spender","type":"address"}],"name":"allowance","outputs":[{"name":"remaining","type":"uint256"}],"payable":false,"stateMutability":"view","type":"function"},
	{"anonymous":false,"inputs":[{"indexed":true,"name":"from","type":"address"},{"indexed":true,"name":"to","type":"address"},{"indexed":false,"name":"value","type":"uint256"}],"name":"Transfer","type":"event"},
	{"anonymous":false,"inputs":[{"indexed":true,"name":"owner","type":"address"},{"indexed":true,"name":"spender","type":"address"},{"indexed":false,"name":"value","type":"uint256"}],"name":"Approval","type":"event"}
]`

// trc20ABI 是上面 JSON 解析后的结果，按方法名/selector 索引
var trc20ABI = mustParseTRC20ABI()

func mustParseTRC20ABI() abi.ABI {
	parsed, err := abi.JSON(strings.NewReader(trc20ABIJSON))
	if err != nil {
		panic(err)
	}
	return parsed
}

// Method 表示从 TriggerSmartContract 的 calldata 中解析出的具体方法调用
type Method interface {
	MethodName() string
}

// TRC20Transfer 表示 TRC20 的 transfer(address _to, uint256 _value) 方法调用。
// 它是 Method，不是 Contract——合约类型（ContractAddress 等）在 TriggerSmartContract 上，
// 这里只有方法本身的入参。按 struct 字段上的 abi tag 直接从 calldata 解码
// （unpackInputs 会自动把解码出的以太坊地址转换成 Tron 地址，不用在这里手动转换）
type TRC20Transfer struct {
	To     address.Address `abi:"_to"`
	Amount *big.Int        `abi:"_value"`
}

func (TRC20Transfer) MethodName() string {
	return "transfer"
}

func DecodeTRC20Method(data []byte) (Method, error) {
	if len(data) < 4 {
		return nil, ErrDataTooShort
	}

	var dst Method

	method, err := trc20ABI.MethodById(data)
	if err != nil {
		return nil, err
	}

	switch method.Name {
	case "transfer":
		dst = new(TRC20Transfer)
	default:
		return nil, fmt.Errorf("unsupported method: %s", method.Name)
	}

	err = unpackInputs(method.Inputs, data[4:], dst)
	if err != nil {
		return nil, err
	}
	return dst, nil
}
