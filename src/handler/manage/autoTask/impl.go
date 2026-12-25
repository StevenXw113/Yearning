package autoTask

import (
	"strings"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type taskSearch struct {
	Current int `json:"current"`
	Size    int `json:"pageSize"`
	Expr    struct {
		Text   string `json:"text"`
		Status *int   `json:"status"`
		Type   *int   `json:"tp"`
	} `json:"expr"`
}

func (s taskSearch) valid() bool {
	e := s.Expr
	if e.Type != nil {
		if _, ok := dbengine.TaskOperationByID(*e.Type); !ok {
			return false
		}
	}
	return e.Status == nil || *e.Status == 0 || *e.Status == 1
}

func (s taskSearch) filtered(db *gorm.DB) *gorm.DB {
	q := db.Model(&model.CoreAutoTask{})
	if k := strings.TrimSpace(s.Expr.Text); k != "" {
		like := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(k) + "%"
		q = q.Where("(name LIKE ? ESCAPE '!' OR source LIKE ? ESCAPE '!' OR data_base LIKE ? ESCAPE '!' OR `table` LIKE ? ESCAPE '!')", like, like, like, like)
	}
	if s.Expr.Status != nil {
		q = q.Where("status = ?", *s.Expr.Status)
	}
	if s.Expr.Type != nil {
		q = q.Where("tp = ?", *s.Expr.Type)
	}
	return q
}

func (s taskSearch) list(db *gorm.DB) (common.PageList[[]model.CoreAutoTask], error) {
	var page common.PageList[[]model.CoreAutoTask]
	if s.Current < 1 {
		s.Current = 1
	}
	if s.Size < 1 || s.Size > 100 {
		s.Size = 10
	}
	q := s.filtered(db)
	if err := q.Session(&gorm.Session{}).Count(&page.Page).Error; err != nil {
		return page, err
	}
	err := q.Order("id DESC").Offset((s.Current - 1) * s.Size).Limit(s.Size).Find(&page.Data).Error
	return page, err
}

type fetchAutoTask struct {
	Task model.CoreAutoTask `json:"task"`
	Tp   string             `json:"tp"`
}

// Zero is an explicit INSERT or disabled state, not a missing JSON field.
func newTaskInput() fetchAutoTask {
	return fetchAutoTask{Task: model.CoreAutoTask{Tp: -1, Status: -1}}
}

func (input fetchAutoTask) valid() bool {
	t := input.Task
	if t.Status != 0 && t.Status != 1 {
		return false
	}
	if input.Tp == "active" {
		return t.ID != 0 && t.TaskId != ""
	}
	_, known := dbengine.TaskOperationByID(t.Tp)
	return input.Tp == "curd" && (t.ID == 0) == (t.TaskId == "") &&
		strings.TrimSpace(t.Name) != "" && known &&
		t.SourceId != "" && t.Source != "" && t.IDC != "" &&
		t.DataBase != "" && t.Table != "" && t.Affectrow <= 2147483647
}

// Check the stored engine, never a client-supplied source label or DB type.
func (input *fetchAutoTask) supported(db *gorm.DB) (bool, error) {
	t := input.Task
	if input.Tp == "active" {
		if t.Status == 0 {
			return true, nil
		}
		if err := db.Select("source_id", "tp").Where("id = ? AND task_id = ?", t.ID, t.TaskId).Take(&t).Error; err != nil {
			return false, err
		}
	}
	var source model.CoreDataSource
	if err := db.Where("source_id = ?", t.SourceId).Take(&source).Error; err != nil {
		return false, err
	}
	op, ok := dbengine.TaskOperationByID(t.Tp)
	if !ok || !op.Supports(source.DBType) || !dbengine.AutoTaskSource(&source) || source.SourceId != t.SourceId {
		return false, nil
	}
	if input.Tp == "curd" {
		input.Task.Source, input.Task.IDC = source.Source, source.IDC
	}
	return true, nil
}

func (input fetchAutoTask) save(db *gorm.DB) error {
	t := input.Task
	if t.TaskId == "" {
		t.TaskId = uuid.NewString()
		return db.Create(&t).Error
	}
	// 指定字段，确保停用、INSERT 和 0 行上限也能覆盖旧值。
	q := db.Model(&model.CoreAutoTask{}).Where("id = ? AND task_id = ?", t.ID, t.TaskId)
	fields := []string{"Status"}
	if input.Tp == "curd" {
		fields = append(fields, "Name", "Tp", "IDC", "SourceId", "Source", "DataBase", "Table", "Affectrow")
	}
	res := q.Select(fields).Updates(&t)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		// MySQL 对未改变内容的更新也可能返回 0。
		var existing model.CoreAutoTask
		return db.Select("id").Where("id = ? AND task_id = ?", t.ID, t.TaskId).Take(&existing).Error
	}
	return nil
}
