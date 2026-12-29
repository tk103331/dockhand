package app

import (
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"echo hi", []string{"echo", "hi"}},
		{`echo "hello world"`, []string{"echo", "hello world"}},
		{`echo 'a b' "c d"`, []string{"echo", "a b", "c d"}},
		{`ls /path/with\ space`, []string{"ls", "/path/with space"}},
		{`sh -c "echo x"`, []string{"sh", "-c", "echo x"}},
		{`echo "unterminated`, []string{"echo", "unterminated"}},
		{"", nil},
		{"   ", nil},
	}
	for _, tc := range cases {
		got := splitCommand(tc.in)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("splitCommand(%q) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}
