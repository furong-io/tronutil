package main

import (
	"fmt"

	"github.com/fbsobreira/gotron-sdk/pkg/client"
	"github.com/fbsobreira/gotron-sdk/pkg/proto/core"
	"github.com/furong-io/tronutil/contract"
)

func main() {
	// 初始化客户端
	c := client.NewGrpcClient("grpc.nile.trongrid.io:50051")
	err := c.Start(client.GRPCInsecure())
	if err != nil {
		panic(err)
	}

	// 获取最新的区块
	block, err := c.GetNowBlock()
	if err != nil {
		panic(err)
	}

	fmt.Println("Now block:", block.BlockHeader.RawData.Number)
	fmt.Println("Tx count:", len(block.Transactions))

	for i, tx := range block.Transactions {
		c, err := contract.ExtractContract(tx.GetTransaction())
		if err != nil {
			fmt.Printf("[%d] Extract contract failed: %v\n", i, err)
			continue
		}

		fmt.Printf("[%d] Contract type: %s\n", i, c.Type)

		contractData, err := contract.ParseContractParameter(c)
		if err != nil {
			fmt.Printf("[%d] Parse contract data failed: %v\n", i, err)
			continue
		}
		fmt.Printf("[%d] Contract parameter(%T): %+v\n", i, contractData, contractData)

		var method contract.Method

		switch param := contractData.(type) {
		case *core.TriggerSmartContract:
			method, err = contract.DecodeTRC20Method(param.Data)
			if err != nil {
				fmt.Printf("[%d] Decode TRC-20 method: %v\n", i, err)
			} else {
				fmt.Printf("[%d] TRC-20 method(%T): %+v\n", i, method, method)
			}
		}

	}

}
