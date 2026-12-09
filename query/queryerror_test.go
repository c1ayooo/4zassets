package query

import (
	"errors"
	"testing"
)

// 语法与校验错误必须能被 errors.Is 识别为同一种「查询无效」——外壳据此把
// 它们答成 400（操作员能改），而磁盘/DB 错误是 500。曾经两类都是裸
// fmt.Errorf，外壳只能一刀切 400。
func TestInvalidQueryErrorsAreSentinelTyped(t *testing.T) {
	if _, err := Parse("== 1"); err == nil || !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("Parse syntax error: err=%v, want ErrInvalidQuery", err)
	}
	if err := Validate("coverage==bogus"); err == nil || !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("Validate field error: err=%v, want ErrInvalidQuery", err)
	}
	// 错误文本保持原样（位置前缀是操作员定位错误的依据）；形状由既有
	// parser/validate 测试钉住，这里不再重复。
}
