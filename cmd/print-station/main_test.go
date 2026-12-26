package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestExecute(t *testing.T) {
	t.Setenv("PRINT_STATION_HOME", "relative")
	for _, c := range []struct {
		args        []string
		code        int
		out, errOut string
	}{
		{[]string{"--version"}, 0, "print-station dev\n", ""},
		{nil, 0, "serve", ""},
		{[]string{"licenses"}, 0, "three.js authors", ""},
		{[]string{"dance"}, 1, "", "✗ unknown command"},
		{[]string{"serve"}, 1, "", "✗ PRINT_STATION_HOME is a full path"},
	} {
		var out, errOut bytes.Buffer

		code := execute(c.args, &out, &errOut)

		if code != c.code || !strings.Contains(out.String(), c.out) || !strings.HasPrefix(errOut.String(), c.errOut) {
			t.Errorf("print-station %v = %d, %q and the error %q, want %d, %q and %q", c.args, code, out.String(), errOut.String(), c.code, c.out, c.errOut)
		}
	}
}
