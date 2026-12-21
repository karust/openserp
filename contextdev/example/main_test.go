package main

import "testing"

func TestExplicitKeySelection(t *testing.T) {
	t.Setenv("CONTEXTDEV_API_KEY", "test-key")
	for _, tc := range []struct {
		args []string
		want string
		send bool
	}{
		{nil, "", false},
		{[]string{"contextdev"}, "", true},
		{[]string{"contextdev", "--with-key"}, "test-key", true},
		{[]string{"other", "--with-key"}, "", false},
		{[]string{"contextdev", "--unknown"}, "", false},
	} {
		key, ok := selectedKey(tc.args)
		if key != tc.want || ok != tc.send {
			t.Errorf("unexpected selection for %v", tc.args)
		}
	}
	t.Setenv("CONTEXTDEV_API_KEY", " ")
	if _, ok := selectedKey([]string{"contextdev", "--with-key"}); ok {
		t.Error("keyed search allowed without credentials")
	}
}
