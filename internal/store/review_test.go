package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
)

func setupTestDB(t *testing.T) (*ReviewStore, func()) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_prism.db")

	store, err := InitReviewStore(dbPath)
	if err != nil {
		t.Fatalf("初始化测试数据库失败: %v", err)
	}

	cleanup := func() {
		sqlDB, _ := store.db.DB()
		if sqlDB != nil {
			sqlDB.Close()
		}
		os.RemoveAll(tmpDir)
	}

	return store, cleanup
}

func TestInitReviewStore(t *testing.T) {
	t.Run("成功初始化数据库", func(t *testing.T) {
		tmpDir := t.TempDir()
		dbPath := filepath.Join(tmpDir, "test.db")

		store, err := InitReviewStore(dbPath)
		if err != nil {
			t.Fatalf("InitReviewStore 失败: %v", err)
		}

		if store == nil {
			t.Fatal("ReviewStore 不应为 nil")
		}

		if store.db == nil {
			t.Fatal("数据库连接不应为 nil")
		}

		sqlDB, _ := store.db.DB()
		if sqlDB != nil {
			defer sqlDB.Close()
		}
	})

	t.Run("无效路径返回错误", func(t *testing.T) {
		_, err := InitReviewStore("/invalid/path/that/does/not/exist/test.db")
		if err == nil {
			t.Error("期望返回错误，但得到 nil")
		}
	})
}

func TestCreateRecord(t *testing.T) {
	store, cleanup := setupTestDB(t)
	defer cleanup()

	t.Run("创建审查记录成功", func(t *testing.T) {
		record := &ReviewRecord{
			Owner:         "microsoft",
			Repo:          "vscode",
			Number:        12345,
			URL:           "https://github.com/microsoft/vscode/pull/12345",
			Status:        ReviewStatusPending,
			RequestPrompt: "Test prompt",
		}

		err := store.CreateRecord(record)
		if err != nil {
			t.Fatalf("CreateRecord 失败: %v", err)
		}

		if record.ID == 0 {
			t.Error("记录 ID 应该被自动设置")
		}

		if record.CreatedAt.IsZero() {
			t.Error("CreatedAt 应该被自动设置")
		}

		if record.UpdatedAt.IsZero() {
			t.Error("UpdatedAt 应该被自动设置")
		}
	})

	t.Run("创建多条记录", func(t *testing.T) {
		records := []*ReviewRecord{
			{Owner: "owner1", Repo: "repo1", Number: 1, Status: ReviewStatusPending},
			{Owner: "owner2", Repo: "repo2", Number: 2, Status: ReviewStatusPending},
			{Owner: "owner3", Repo: "repo3", Number: 3, Status: ReviewStatusPending},
		}

		for _, record := range records {
			if err := store.CreateRecord(record); err != nil {
				t.Fatalf("创建记录 %d 失败: %v", record.Number, err)
			}
		}

		for i, record := range records {
			if record.ID == 0 {
				t.Errorf("记录 %d 的 ID 应该被设置", i+1)
			}
		}
	})
}

func TestUpdateStatus(t *testing.T) {
	store, cleanup := setupTestDB(t)
	defer cleanup()

	record := &ReviewRecord{
		Owner:  "test",
		Repo:   "test",
		Number: 1,
		Status: ReviewStatusPending,
	}
	if err := store.CreateRecord(record); err != nil {
		t.Fatalf("创建记录失败: %v", err)
	}

	t.Run("更新状态为 running", func(t *testing.T) {
		err := store.UpdateStatus(record.ID, ReviewStatusRunning, "")
		if err != nil {
			t.Fatalf("UpdateStatus 失败: %v", err)
		}

		updated, err := store.GetRecordByID(record.ID)
		if err != nil {
			t.Fatalf("GetRecordByID 失败: %v", err)
		}

		if updated.Status != ReviewStatusRunning {
			t.Errorf("状态应该是 running，实际是 %s", updated.Status)
		}
	})

	t.Run("更新状态并添加错误信息", func(t *testing.T) {
		errMsg := "connection timeout"
		err := store.UpdateStatus(record.ID, ReviewStatusFailed, errMsg)
		if err != nil {
			t.Fatalf("UpdateStatus 失败: %v", err)
		}

		updated, err := store.GetRecordByID(record.ID)
		if err != nil {
			t.Fatalf("GetRecordByID 失败: %v", err)
		}

		if updated.Status != ReviewStatusFailed {
			t.Errorf("状态应该是 failed，实际是 %s", updated.Status)
		}

		if updated.Error != errMsg {
			t.Errorf("错误信息应该是 '%s'，实际是 '%s'", errMsg, updated.Error)
		}
	})
}

func TestCompleteRecord(t *testing.T) {
	store, cleanup := setupTestDB(t)
	defer cleanup()

	record := &ReviewRecord{
		Owner:  "test",
		Repo:   "test",
		Number: 1,
		Status: ReviewStatusRunning,
	}
	if err := store.CreateRecord(record); err != nil {
		t.Fatalf("创建记录失败: %v", err)
	}

	t.Run("完成记录成功", func(t *testing.T) {
		result := "Code looks good! LGTM."
		duration := int64(120)
		reviewedBy := "mimo-v2.5-pro"

		err := store.CompleteRecord(record.ID, result, duration, reviewedBy)
		if err != nil {
			t.Fatalf("CompleteRecord 失败: %v", err)
		}

		updated, err := store.GetRecordByID(record.ID)
		if err != nil {
			t.Fatalf("GetRecordByID 失败: %v", err)
		}

		if updated.Status != ReviewStatusCompleted {
			t.Errorf("状态应该是 completed，实际是 %s", updated.Status)
		}

		if updated.ResponseResult != result {
			t.Errorf("结果应该是 '%s'，实际是 '%s'", result, updated.ResponseResult)
		}

		if updated.Duration != duration {
			t.Errorf("时长应该是 %d，实际是 %d", duration, updated.Duration)
		}

		if updated.ReviewedBy != reviewedBy {
			t.Errorf("审查者应该是 '%s'，实际是 '%s'", reviewedBy, updated.ReviewedBy)
		}

		if updated.UpdatedAt.IsZero() {
			t.Error("UpdatedAt 应该被更新")
		}
	})
}

func TestGetRecordByID(t *testing.T) {
	store, cleanup := setupTestDB(t)
	defer cleanup()

	t.Run("获取存在的记录", func(t *testing.T) {
		record := &ReviewRecord{
			Owner:  "owner",
			Repo:   "repo",
			Number: 42,
			URL:    "https://example.com/pr/42",
			Status: ReviewStatusPending,
		}
		if err := store.CreateRecord(record); err != nil {
			t.Fatalf("创建记录失败: %v", err)
		}

		retrieved, err := store.GetRecordByID(record.ID)
		if err != nil {
			t.Fatalf("GetRecordByID 失败: %v", err)
		}

		if retrieved.Owner != record.Owner {
			t.Errorf("Owner 不匹配: 期望 %s, 实际 %s", record.Owner, retrieved.Owner)
		}

		if retrieved.Repo != record.Repo {
			t.Errorf("Repo 不匹配: 期望 %s, 实际 %s", record.Repo, retrieved.Repo)
		}

		if retrieved.Number != record.Number {
			t.Errorf("Number 不匹配: 期望 %d, 实际 %d", record.Number, retrieved.Number)
		}
	})

	t.Run("获取不存在的记录返回 gorm.ErrRecordNotFound", func(t *testing.T) {
		_, err := store.GetRecordByID(99999)
		if err != gorm.ErrRecordNotFound {
			t.Errorf("应该返回 gorm.ErrRecordNotFound，实际是 %v", err)
		}
	})
}

func TestListRecords(t *testing.T) {
	store, cleanup := setupTestDB(t)
	defer cleanup()

	records := []*ReviewRecord{
		{Owner: "org1", Repo: "repo1", Number: 1, Status: ReviewStatusCompleted},
		{Owner: "org1", Repo: "repo1", Number: 2, Status: ReviewStatusCompleted},
		{Owner: "org1", Repo: "repo2", Number: 3, Status: ReviewStatusFailed},
		{Owner: "org2", Repo: "repo3", Number: 4, Status: ReviewStatusCompleted},
	}

	for _, record := range records {
		if err := store.CreateRecord(record); err != nil {
			t.Fatalf("创建记录失败: %v", err)
		}
	}

	t.Run("列出所有记录", func(t *testing.T) {
		all, err := store.ListRecords("", "", 100)
		if err != nil {
			t.Fatalf("ListRecords 失败: %v", err)
		}

		if len(all) != len(records) {
			t.Errorf("应该返回 %d 条记录，实际 %d", len(records), len(all))
		}
	})

	t.Run("按仓库过滤", func(t *testing.T) {
		filtered, err := store.ListRecords("org1", "repo1", 100)
		if err != nil {
			t.Fatalf("ListRecords 失败: %v", err)
		}

		if len(filtered) != 2 {
			t.Errorf("应该返回 2 条记录，实际 %d", len(filtered))
		}

		for _, r := range filtered {
			if r.Owner != "org1" || r.Repo != "repo1" {
				t.Errorf("记录应该属于 org1/repo1，实际 %s/%s", r.Owner, r.Repo)
			}
		}
	})

	t.Run("限制返回数量", func(t *testing.T) {
		limited, err := store.ListRecords("", "", 2)
		if err != nil {
			t.Fatalf("ListRecords 失败: %v", err)
		}

		if len(limited) != 2 {
			t.Errorf("应该返回 2 条记录，实际 %d", len(limited))
		}
	})

	t.Run("空结果", func(t *testing.T) {
		empty, err := store.ListRecords("nonexistent", "repo", 100)
		if err != nil {
			t.Fatalf("ListRecords 失败: %v", err)
		}

		if len(empty) != 0 {
			t.Errorf("应该返回 0 条记录，实际 %d", len(empty))
		}
	})
}

func TestReviewRecordTimestamps(t *testing.T) {
	store, cleanup := setupTestDB(t)
	defer cleanup()

	beforeCreate := time.Now()

	record := &ReviewRecord{
		Owner:  "test",
		Repo:   "test",
		Number: 1,
		Status: ReviewStatusPending,
	}

	if err := store.CreateRecord(record); err != nil {
		t.Fatalf("创建记录失败: %v", err)
	}

	afterCreate := time.Now()

	if record.CreatedAt.Before(beforeCreate) || record.CreatedAt.After(afterCreate) {
		t.Error("CreatedAt 应该在创建操作的时间范围内")
	}

	time.Sleep(10 * time.Millisecond)

	if err := store.UpdateStatus(record.ID, ReviewStatusRunning, ""); err != nil {
		t.Fatalf("更新状态失败: %v", err)
	}

	retrieved, _ := store.GetRecordByID(record.ID)
	if !retrieved.UpdatedAt.After(record.CreatedAt) {
		t.Error("UpdatedAt 应该在 CreatedAt 之后")
	}
}

func TestReviewStatusConstants(t *testing.T) {
	tests := []struct {
		status ReviewStatus
		want   string
	}{
		{ReviewStatusPending, "pending"},
		{ReviewStatusRunning, "running"},
		{ReviewStatusCompleted, "completed"},
		{ReviewStatusFailed, "failed"},
	}

	for _, tt := range tests {
		if string(tt.status) != tt.want {
			t.Errorf("ReviewStatus 字符串应该是 '%s'，实际 '%s'", tt.want, tt.status)
		}
	}
}

func TestTableName(t *testing.T) {
	record := ReviewRecord{}
	expected := "review_records"

	if record.TableName() != expected {
		t.Errorf("表名应该是 '%s'，实际 '%s'", expected, record.TableName())
	}
}
