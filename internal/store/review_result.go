package store

import (
	"fmt"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type ReviewStore struct {
	db *gorm.DB
}

func InitReviewStore(dbPath string) (*ReviewStore, error) {
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Error),
	})
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败: %w", err)
	}

	if err := db.AutoMigrate(&ReviewRecord{}); err != nil {
		return nil, fmt.Errorf("迁移数据库表失败: %w", err)
	}

	return &ReviewStore{db: db}, nil
}

func (s *ReviewStore) CreateRecord(record *ReviewRecord) error {
	return s.db.Create(record).Error
}

func (s *ReviewStore) UpdateStatus(id uint, status ReviewStatus, errMsg string) error {
	updates := map[string]interface{}{
		"status": status,
	}
	if errMsg != "" {
		updates["error"] = errMsg
	}
	return s.db.Model(&ReviewRecord{}).Where("id = ?", id).Updates(updates).Error
}

func (s *ReviewStore) CompleteRecord(id uint, result string, duration int64, reviewedBy string) error {
	return s.db.Model(&ReviewRecord{}).Where("id = ?", id).Updates(map[string]interface{}{
		"status":          ReviewStatusCompleted,
		"response_result": result,
		"duration":        duration,
		"reviewed_by":     reviewedBy,
	}).Error
}

func (s *ReviewStore) GetRecordByID(id uint) (*ReviewRecord, error) {
	var record ReviewRecord
	if err := s.db.First(&record, id).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func (s *ReviewStore) ListRecords(owner, repo string, limit int) ([]ReviewRecord, error) {
	var records []ReviewRecord
	query := s.db.Order("created_at DESC").Limit(limit)

	if owner != "" && repo != "" {
		query = query.Where("owner = ? AND repo = ?", owner, repo)
	}

	if err := query.Find(&records).Error; err != nil {
		return nil, err
	}
	return records, nil
}

func (s *ReviewStore) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return fmt.Errorf("获取底层数据库连接失败: %w", err)
	}
	return sqlDB.Close()
}
