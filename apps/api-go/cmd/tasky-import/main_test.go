package main

import "testing"

func TestImportCommandNeverApplies(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		args []string
		code int
	}{
		{nil, 2},
		{[]string{root, "--apply"}, 2},
		{[]string{root, "--apply", "--respaldo-confirmado"}, 1},
		{[]string{"--inventory", root, "--apply"}, 2},
		{[]string{"--inventory", root}, 0},
	} {
		if got := run(tc.args); got != tc.code {
			t.Errorf("args %v exit %d want %d", tc.args, got, tc.code)
		}
	}
}
