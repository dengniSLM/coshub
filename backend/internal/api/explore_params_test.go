package api

import (
	"reflect"
	"testing"
)

func TestParseCSVInt64IDs(t *testing.T) {
	got := parseCSVInt64IDs(" 101, 202 ,abc, -3, 0, 101, 305, 409 ", 3)
	want := []int64{101, 202, 305}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseCSVInt64IDs 解析不符: got=%v want=%v", got, want)
	}

	if parseCSVInt64IDs("   ", 10) != nil {
		t.Fatalf("空白字符串应返回 nil")
	}
}
