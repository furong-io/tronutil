package contract

import (
	"fmt"
	"reflect"

	"github.com/ethereum/go-ethereum/accounts/abi"
	ethCommon "github.com/ethereum/go-ethereum/common"
	"github.com/fbsobreira/gotron-sdk/pkg/address"
)

var (
	addressType      = reflect.TypeFor[address.Address]()
	ethAddressType   = reflect.TypeFor[ethCommon.Address]()
	addressSliceType = reflect.TypeFor[[]address.Address]()
)

// unpackInputs 解析 calldata（不含前 4 字节 selector），
// 并按 v 的 struct 字段上的 `abi:"..."` tag 把参数复制进 v（v 必须是指向 struct 的指针）。
//
// go-ethereum 的 abi 库只认识它自己的 common.Address（底层是定长数组），
// 不认识 Tron 的 address.Address（底层是 slice），没法直接 Copy 进去。
// 这里把 v 里类型是 address.Address/[]address.Address 的字段换成 common.Address/[]common.Address
// 造一个临时的"影子" struct 交给 abi.Copy 解码，再把结果转换写回 v，
// 这样各合约的 decode 函数只要把地址字段声明成 Tron 地址类型即可，不用再手动转换。
func unpackInputs(args abi.Arguments, data []byte, v any) error {
	dstPtr := reflect.ValueOf(v)
	if dstPtr.Kind() != reflect.Pointer || dstPtr.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("unpack inputs: v must be a pointer to struct, got %T", v)
	}
	dst := dstPtr.Elem()

	shadowType, fieldNames := addressShadowStruct(dst.Type())

	values, err := args.Unpack(data)
	if err != nil {
		return fmt.Errorf("unpack inputs: %w", err)
	}

	shadow := reflect.New(shadowType)
	if err := args.Copy(shadow.Interface(), values); err != nil {
		return fmt.Errorf("copy inputs: %w", err)
	}

	for _, name := range fieldNames {
		setConvertedAddress(dst.FieldByName(name), shadow.Elem().FieldByName(name))
	}
	return nil
}

// addressShadowStruct 根据 dstType 构造一个字段集相同、但把 address.Address/[]address.Address
// 换成 common.Address/[]common.Address 的"影子"类型，供 go-ethereum 的 abi.Copy 解码使用；
// 只保留带 abi tag 的字段，其他字段（如内嵌的 TriggerSmartContract）不参与解码
func addressShadowStruct(dstType reflect.Type) (reflect.Type, []string) {
	var (
		fields     []reflect.StructField
		fieldNames []string
	)

	for i := range dstType.NumField() {
		f := dstType.Field(i)
		if _, ok := f.Tag.Lookup("abi"); !ok {
			continue
		}

		switch f.Type {
		case addressType:
			f.Type = ethAddressType
		case addressSliceType:
			f.Type = reflect.SliceOf(ethAddressType)
		}
		fields = append(fields, f)
		fieldNames = append(fieldNames, dstType.Field(i).Name)
	}

	return reflect.StructOf(fields), fieldNames
}

// setConvertedAddress 把 shadow 里解码出的值写回 dst，如果目标字段是 Tron 地址类型则先做转换
func setConvertedAddress(dst, shadow reflect.Value) {
	switch dst.Type() {
	case addressType:
		ethAddr := shadow.Interface().(ethCommon.Address)
		dst.Set(reflect.ValueOf(address.BytesToAddress(ethAddr.Bytes())))
	case addressSliceType:
		ethAddrs := shadow.Interface().([]ethCommon.Address)
		result := make([]address.Address, len(ethAddrs))
		for i, a := range ethAddrs {
			result[i] = address.BytesToAddress(a.Bytes())
		}
		dst.Set(reflect.ValueOf(result))
	default:
		dst.Set(shadow)
	}
}
