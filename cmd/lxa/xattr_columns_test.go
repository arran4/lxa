package main

import (
	"bytes"
	"testing"

	"github.com/arran4/lxa/internal/cli"
)

func TestXattrColumnInvalidOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"missing", []string{"--xattr-column"}, "--xattr-column requires an attribute name"},
		{"empty", []string{"--xattr-column="}, "--xattr-column requires an attribute name"},
		{"negative-width", []string{"--max-xattr-width=-1"}, "--max-xattr-width requires a non-negative integer"},
		{"next-flag", []string{"--xattr-column", "--header"}, "--xattr-column requires an attribute name"},
		{"json", []string{"--xattr-column=user.note", "--json"}, "--xattr-column requires a tabular listing (not mutation, inspect, JSON or multi-column output)"},
		{"inspect", []string{"inspect", "--xattr-column=user.note"}, "--xattr-column requires a tabular listing (not mutation, inspect, JSON or multi-column output)"},
		{"mutate", []string{"--xattr-column=user.note", "--clear-tags"}, "--xattr-column requires a tabular listing (not mutation, inspect, JSON or multi-column output)"},
		{"multi", []string{"--xattr-column=user.note", "-C"}, "--xattr-column requires a tabular listing (not mutation, inspect, JSON or multi-column output)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			err := cli.Run(tc.args, &out, &errOut)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got error %v, want %q", err, tc.want)
			}
			if out.Len() != 0 {
				t.Errorf("unexpected output: %q", out.String())
			}
		})
	}
}
