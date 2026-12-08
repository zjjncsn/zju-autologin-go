package prompt

import (
	"bytes"
	"golang.org/x/term"
	"io"
	"strings"
	"testing"
)

func TestPromptDoesNotEchoPassword(t *testing.T) {
	var output bytes.Buffer
	console := struct {
		io.Reader
		io.Writer
	}{strings.NewReader("test\rprivate-test-value\r"), &output}
	username, password, err := readCredentials(term.NewTerminal(console, "Account: "))
	if err != nil || username != "test" || password != "private-test-value" {
		t.Fatal("incorrect prompt result")
	}
	if strings.Contains(output.String(), password) {
		t.Fatal("password was echoed")
	}
}
