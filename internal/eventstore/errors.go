package eventstore

import (
	"errors"
	"fmt"
)

type VersionConflictError struct {
	StreamID string
	Expected int64
	Actual   int64
}

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf("事件流版本冲突：流 %s 期望版本 %d，实际版本 %d", e.StreamID, e.Expected, e.Actual)
}

func IsVersionConflict(err error) bool {
	var target *VersionConflictError
	return errors.As(err, &target)
}
