package syncer

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/ethclient"

	"fork-practice/db"
)

// Syncer 区块同步器
type Syncer struct {
	client  *ethclient.Client // 以太坊节点客户端
	blockDB *db.BlockDB       // 数据库操作
}

// NewSyncer 创建同步器
func NewSyncer(client *ethclient.Client, blockDB *db.BlockDB) *Syncer {
	return &Syncer{
		client:  client,
		blockDB: blockDB,
	}
}

// FetchAndSaveBlock 从链上获取指定高度的区块并保存到数据库
func (s *Syncer) FetchAndSaveBlock(ctx context.Context, height uint64) (*db.Block, error) {
	// 1. 从链上获取区块
	// big.NewInt 是因为 BlockByNumber 需要 *big.Int 类型
	block, err := s.client.BlockByNumber(ctx, big.NewInt(int64(height)))
	if err != nil {
		return nil, fmt.Errorf("获取区块 %d 失败: %w", height, err)
	}

	// 2. 转换为我们的 Block 结构体
	// block.Hash()       返回 common.Hash 类型，调用 Hex() 转为 "0x..." 字符串
	// block.ParentHash() 返回父区块哈希
	// block.Time()       返回 Unix 时间戳（秒）
	dbBlock := &db.Block{
		Height:     height,
		Hash:       block.Hash().Hex(),       // 例如 "0x1a2b3c..."
		ParentHash: block.ParentHash().Hex(), // 例如 "0x4d5e6f..."
		Timestamp:  block.Time(),             // 例如 1711234567
	}

	// 3. 存入数据库
	if err := s.blockDB.SaveBlock(dbBlock); err != nil {
		return nil, fmt.Errorf("保存区块 %d 失败: %w", height, err)
	}

	return dbBlock, nil
}

// GetChainHeight 获取链上最新区块高度
func (s *Syncer) GetChainHeight(ctx context.Context) (uint64, error) {
	return s.client.BlockNumber(ctx)
}

// GetLocalHeight 获取本地数据库中最新区块高度
// 如果数据库为空，返回 0
func (s *Syncer) GetLocalHeight() (uint64, error) {
	block, err := s.blockDB.GetLatestBlock()
	if err != nil {
		return 0, err
	}
	if block == nil {
		return 0, nil // 数据库为空
	}
	return block.Height, nil
}

// SaveBlock 保存区块到数据库（已经有区块数据时使用）
func (s *Syncer) SaveBlock(block *db.Block) error {
	return s.blockDB.SaveBlock(block)
}

// CheckReorg 检测指定高度是否发生了 Reorg
//
// 检测逻辑：
//   - 从链上获取高度 height 的区块
//   - 获取其 parentHash
//   - 与数据库中高度 (height-1) 的 hash 比较
//
// 返回值：
//   - reorged: true 表示发生了 Reorg
//   - chainBlock: 链上该高度的区块信息
//   - err: 错误信息
func (s *Syncer) CheckReorg(ctx context.Context, height uint64) (reorged bool, chainBlock *db.Block, err error) {
	// 1. 从链上获取指定高度的区块
	block, err := s.client.BlockByNumber(ctx, big.NewInt(int64(height)))
	if err != nil {
		return false, nil, fmt.Errorf("获取区块 %d 失败: %w", height, err)
	}
	
	// 转换为我们的结构体
	chainBlock = &db.Block{
		Height:     height,
		Hash:       block.Hash().Hex(),
		ParentHash: block.ParentHash().Hex(),
		Timestamp:  block.Time(),
	}

	// 2. 如果是创世区块（height=0），没有父区块，不可能 Reorg
	if height == 0 {
		return false, chainBlock, nil
	}

	// 3. 获取数据库中高度 (height-1) 的区块
	dbBlock, err := s.blockDB.GetBlockByHeight(height - 1)
	if err != nil {
		return false, nil, fmt.Errorf("查询数据库区块 %d 失败: %w", height-1, err)
	}

	// 4. 如果数据库中没有 (height-1)，说明还没同步到这里，不算 Reorg
	if dbBlock == nil {
		return false, chainBlock, nil
	}

	// 5. 核心检测：比较 parentHash
	// 链上区块的 parentHash 应该等于数据库中上一区块的 hash
	if chainBlock.ParentHash != dbBlock.Hash {
		// 不等！发生了 Reorg
		return true, chainBlock, nil
	}

	// 相等，正常
	return false, chainBlock, nil
}

// HandleReorg 处理 Reorg：找到分叉点，回滚数据库
//
// 执行流程：
//   1. 从 startHeight 往回找，直到链上区块的 parentHash == 数据库中上一区块的 hash
//   2. 找到分叉点后，删除数据库中分叉点及以后的所有区块
//
// 参数：
//   - startHeight: 开始检查的高度（通常是发现 Reorg 的高度）
//
// 返回值：
//   - forkHeight: 分叉点高度（从这个高度开始重新同步）
//   - deletedCount: 删除的区块数量
//   - err: 错误信息
func (s *Syncer) HandleReorg(ctx context.Context, startHeight uint64) (forkHeight uint64, deletedCount int64, err error) {
	fmt.Printf("开始查找分叉点，从高度 %d 往回找...\n", startHeight)

	// Step 1: 从 startHeight 往回找分叉点
	for height := startHeight; height>0; height--{
		//从链上获取当前高度的区块
		chainBlock, err := s.client.BlockByNumber(ctx, big.NewInt(int64(height)))
		if err != nil {
			return 0, 0, fmt.Errorf("获取链上区块%d失败:%w",height,err)
		}

		//判断数据库有没有同步到最新区块的上一区块
		dbBlock, err := s.blockDB.GetBlockByHeight(height - 1)
		if err != nil {
			return 0, 0, fmt.Errorf("查询数据库区块 %d 失败: %w", height-1, err)
		}

		if dbBlock == nil {
			forkHeight = height
			fmt.Printf("找到分叉点: 高度 %d（数据库中无更早记录）\n", forkHeight)
			break
		}

		//核心判断: 链上区块的 parentHash == 数据库中上一区块的 hash?
		if chainBlock.ParentHash().Hex() == dbBlock.Hash {
			// 匹配！说明从这个高度开始分叉
			forkHeight = height
			fmt.Printf("找到分叉点: 高度 %d\n", forkHeight)
			fmt.Printf("链上 %d 的 parentHash: %s\n", height, chainBlock.ParentHash().Hex()[:18])
			fmt.Printf("数据库 %d 的 hash:       %s\n", height-1, dbBlock.Hash[:18])
			break
		}

		fmt.Printf("高度 %d: parentHash 不匹配，继续往回找...\n", height)
	}

	//step 2: 回滚数据库，删除分叉点及以后的所有区块
	deletedCount, err = s.blockDB.DeleteBlocksAbove(forkHeight)
	if err != nil {
		return 0, 0, fmt.Errorf("回滚数据库失败: %w", err)
	}

	fmt.Printf("已回滚: 删除了 %d 个区块（高度 >= %d）\n", deletedCount, forkHeight)

	return forkHeight, deletedCount, nil
}
