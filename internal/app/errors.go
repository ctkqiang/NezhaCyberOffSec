package app

import (
	"errors"
	"fmt"
)

var (
	ErrRunNotFound      = errors.New("运行不存在")
	ErrStepNotFound     = errors.New("步骤不存在")
	ErrRunStopped       = errors.New("运行已终止，无法继续操作")
	ErrKillSwitchActive = errors.New("Kill switch 已触发，拒绝创建新运行")
)

type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string {
	return e.Message
}

func invalidf(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

func IsValidationError(err error) bool {
	var target *ValidationError
	return errors.As(err, &target)
}
