package query

import (
	"errors"
	"fmt"
)

// ErrInvalidQuery 是语法解析与字段校验错误的共同哨兵：两类错误的成因都是
// 「这条查询写错了」（操作员能改），与磁盘、数据库的内部失败不同类——
// errors.Is(err, ErrInvalidQuery) 是调用方区分 400 与 500 的依据。
// 文本形状不变：位置前缀（%d:%d）仍由 errorf 生成。
var ErrInvalidQuery = errors.New("无效查询")

// queryError wraps one syntax or validation failure with the shared
// sentinel. Error() renders exactly the text the plain fmt.Errorf form used
// to produce, so existing callers and tests see no change.
type queryError struct {
	sentinel error
	msg      string
}

func (e *queryError) Error() string { return e.msg }

func (e *queryError) Unwrap() error { return e.sentinel }

func wrapQueryError(sentinel error, msg string) error {
	return &queryError{sentinel: sentinel, msg: msg}
}

// Invalidf wraps one caller-side failure in the invalid-query class while
// keeping the rendered text exactly as the caller wrote it. Store's cursor
// decode reuses this class: a broken page token is an operator-correctable
// input, the same "this query is wrong" family as a syntax error.
func Invalidf(format string, args ...any) error {
	return wrapQueryError(ErrInvalidQuery, fmt.Sprintf(format, args...))
}

// IsInvalid reports whether err is (or wraps) the invalid-query sentinel:
// syntax and validation failures share it, so callers answer them 400 with
// the verbatim reason and everything else as an internal failure.
func IsInvalid(err error) bool { return errors.Is(err, ErrInvalidQuery) }
