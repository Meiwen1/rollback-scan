package db

import (
	"errors"
	"fmt"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Block 区块信息，只保留 Reorg 检测必需的字段
// GORM 通过 struct tag 定义表结构
type Block struct {
	Height     uint64 `gorm:"primaryKey"` // 主键
	Hash       string `gorm:"size:66;not null"`
	ParentHash string `gorm:"size:66;not null"`
	Timestamp  uint64 `gorm:"not null"`
}

// TableName 指定表名（GORM 默认会用复数 blocks）
func (Block) TableName() string {
	return "blocks"
}

// BlockDB 封装 GORM 操作
type BlockDB struct {
	db *gorm.DB
}

// NewBlockDB 创建数据库连接并自动建表
// dsn 格式: "user:password@tcp(host:port)/dbname?charset=utf8mb4&parseTime=True&loc=Local"
func NewBlockDB(dsn string) (*BlockDB, error) {
	// 1. 连接数据库
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent), // 关闭 SQL 日志，可改为 logger.Info 查看
	})
	if err != nil {
		return nil, fmt.Errorf("连接数据库失败: %w", err)
	}

	// 2. 自动建表（如果表不存在则创建，存在则检查字段）
	if err := db.AutoMigrate(&Block{}); err != nil {
		return nil, fmt.Errorf("自动建表失败: %w", err)
	}

	return &BlockDB{db: db}, nil
}

// Close 关闭数据库连接
func (b *BlockDB) Close() error {
	sqlDB, err := b.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// SaveBlock 保存区块（存在则更新，不存在则插入）
func (b *BlockDB) SaveBlock(block *Block) error {
	// Save: 主键存在则 UPDATE，不存在则 INSERT
	return b.db.Save(block).Error
}

// GetBlockByHeight 根据高度查询区块
func (b *BlockDB) GetBlockByHeight(height uint64) (*Block, error) {
	var block Block
	err := b.db.Where("height = ?", height).First(&block).Error
	//errors.Is(err, gorm.ErrRecordNotFound) 是判断数据库里有没有这条数据
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil // 没找到返回 nil
	}
	//这里是出现真正的错误(比如链接断了或者sql语法错误）
	if err != nil {
		return nil, err
	}
	return &block, nil
}

// GetLatestBlock 获取最新区块（高度最大）
func (b *BlockDB) GetLatestBlock() (*Block, error) {
	var block Block

	err := b.db.Order("height DESC").First(&block).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return &block, nil
}

// DeleteBlocksAbove 删除指定高度及以上的区块（Reorg 回滚用）
func (b *BlockDB) DeleteBlocksAbove(height uint64) (int64, error) {
	result := b.db.Where("height >= ?", height).Delete(&Block{})
	return result.RowsAffected, result.Error
}
