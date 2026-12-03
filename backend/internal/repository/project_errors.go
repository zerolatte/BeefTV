package repository

import (
	"errors"
	"strings"
)

var ErrProjectNameConflict = errors.New("project name already exists")

// 仅将项目名称索引冲突映射为业务错误，主键或工作流约束失败仍保留原始诊断。
func projectWriteError(err error) error {
	if isUniqueConstraint(err) && strings.Contains(err.Error(), "projects.user_id, projects.name") {
		return ErrProjectNameConflict
	}
	return err
}
