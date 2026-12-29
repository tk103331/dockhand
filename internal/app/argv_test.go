package app

import (
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    []string
		wantErr bool
	}{
		{"plain", "echo hi", []string{"echo", "hi"}, false},
		{"double quoted", `echo "hello world"`, []string{"echo", "hello world"}, false},
		{"mixed quotes", `echo 'a b' "c d"`, []string{"echo", "a b", "c d"}, false},
		{"backslash escape", `ls /path/with\ space`, []string{"ls", "/path/with space"}, false},
		{"sh -c", `sh -c "echo x"`, []string{"sh", "-c", "echo x"}, false},
		{"empty quoted arg", `echo "" tail`, []string{"echo", "", "tail"}, false},
		{"windows path in quotes", `echo "C:\dir\file"`, []string{"echo", `C:\dir\file`}, false},
		{"escaped quote", `echo "a\"b"`, []string{"echo", `a"b`}, false},
		{"escaped backslash", `echo "a\\b"`, []string{"echo", `a\b`}, false},
		{"empty string", "", nil, false},
		{"whitespace only", "   ", nil, false},
		{"unterminated double quote", `echo "unterminated`, nil, true},
		{"unterminated single quote", `echo 'unterminated`, nil, true},
		{"dangling escape", `echo hi\`, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := splitCommand(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("splitCommand(%q) = %#v, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("splitCommand(%q) error: %v", tc.in, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("splitCommand(%q) = %#v, want %#v", tc.in, got, tc.want)
			}
		})
	}
}
