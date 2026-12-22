package server

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestScanStream(t *testing.T) {
	for _, reply := range []string{"stream: OK\x00", "stream: Test FOUND\x00", "ERROR\x00", "stream: OK"} {
		var out bytes.Buffer
		err := scanStream(struct {
			io.Reader
			io.Writer
		}{strings.NewReader(reply), &out}, strings.NewReader("abc"))
		if (err == nil) != (reply == "stream: OK\x00") || errors.Is(err, infected) != strings.Contains(reply, "FOUND") || out.String() != "zINSTREAM\x00\x00\x00\x00\x03abc\x00\x00\x00\x00" {
			t.Fatal(reply, err, out.Bytes())
		}
	}
}
