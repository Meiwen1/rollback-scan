package main

import (
	"context"
	"fmt"
	"log"

	"github.com/ethereum/go-ethereum/ethclient"

	"fork-practice/db"
	"fork-practice/syncer"
)

// 配置
const (
	rpcUrl   = "https://ethereum-sepolia-rpc.publicnode.com"
	mysqlDSN = "root:2628364348aA!@tcp(localhost:3306)/fork_practice?charset=utf8mb4&parseTime=True&loc=Local" // TODO: 改成你的密码
)

func main() {
	ctx := context.Background()

	// 1. 连接以太坊节点
	client, err := ethclient.Dial(rpcUrl)
	if err != nil {
		log.Fatalf("RPC连接失败: %v", err)
	}
	defer client.Close()
	fmt.Println("节点连接成功")

	// 2. 连接数据库
	blockDB, err := db.NewBlockDB(mysqlDSN)
	if err != nil {
		log.Fatalf("数据库连接失败: %v", err)
	}
	defer blockDB.Close()
	fmt.Println("数据库连接成功")

	// 3. 创建同步器
	s := syncer.NewSyncer(client, blockDB)

	// 4. 获取链上最新高度
	chainHeight, err := s.GetChainHeight(ctx)
	if err != nil {
		log.Fatalf("获取链上高度失败: %v", err)
	}
	fmt.Printf("链上最新高度: %d\n", chainHeight)

	// 5. 获取本地最新高度
	localHeight, err := s.GetLocalHeight()
	if err != nil {
		log.Fatalf("获取本地高度失败: %v", err)
	}
	fmt.Printf("本地最新高度: %d\n", localHeight)

	// 6. 确定同步起始高度
	var startHeight uint64
	if localHeight == 0 {
		// 数据库为空，从链上最新高度前 10 个区块开始（演示用）
		startHeight = chainHeight - 10
		fmt.Printf("\n数据库为空，从高度 %d 开始同步\n", startHeight)
	} else {
		// 数据库有数据，从 localHeight+1 开始
		startHeight = localHeight + 1
		fmt.Printf("\n从高度 %d 继续同步\n", startHeight)
	}

	// 7. 同步循环
	for h := startHeight; h <= chainHeight; h++ {
		// Step A: 检测是否发生 Reorg
		reorged, chainBlock, err := s.CheckReorg(ctx, h)
		if err != nil {
			log.Printf("检测 Reorg 失败: %v", err)
			continue
		}

		// Step B: 如果发生 Reorg，执行回扫
		if reorged {
			fmt.Printf("\n检测到 Reorg！高度 %d\n", h)

			// 执行回扫
			forkHeight, deletedCount, err := s.HandleReorg(ctx, h)
			if err != nil {
				log.Fatalf("回扫失败: %v", err)
			}

			fmt.Printf("回扫完成，删除了 %d 个区块，从高度 %d 重新同步\n\n", deletedCount, forkHeight)

			// 重置同步起点
			h = forkHeight - 1 // 下一轮循环会 h++，所以这里 -1
			continue
		}

		// Step C: 正常情况，保存区块
		if err := s.SaveBlock(chainBlock); err != nil {
			log.Printf("保存区块 %d 失败: %v", h, err)
			continue
		}

		fmt.Printf("区块 %d | Hash: %s... | Parent: %s...\n",
			chainBlock.Height,
			chainBlock.Hash[:18],
			chainBlock.ParentHash[:18],
		)
	}

	fmt.Println("\n同步完成！")
}
