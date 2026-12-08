package prompt

import (
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

func openTerminal(label string) (*term.Terminal, func(), error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, nil, errors.New("input requires an interactive terminal")
	}
	mode, err := term.MakeRaw(fd)
	if err != nil {
		return nil, nil, errors.New("could not configure terminal input")
	}

	console := struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stderr}
	return term.NewTerminal(console, label), func() { _ = term.Restore(fd, mode) }, nil
}

func Credentials() (string, string, error) {
	console, restore, err := openTerminal("校园网账号: ")
	if err != nil {
		return "", "", err
	}
	defer restore()
	return readCredentials(console)
}

func ACID(suggested string) (string, error) {
	label := "输入门户 ac_id（留空取消）: "
	if suggested != "" {
		label = "门户提供 ac_id " + suggested + "（回车接受，或输入其他编号）: "
	}
	console, restore, err := openTerminal(label)
	if err != nil {
		return "", errors.New("run setup interactively or supply --ac-id <number>")
	}
	defer restore()
	value, err := console.ReadLine()
	if err != nil {
		return "", errors.New("ac_id input cancelled")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		value = suggested
	}
	if value == "" {
		return "", errors.New("ac_id input cancelled")
	}
	return value, nil
}

func readCredentials(console *term.Terminal) (string, string, error) {
	username, err := console.ReadLine()
	if err != nil {
		return "", "", errors.New("account input cancelled")
	}
	username = strings.TrimSpace(username)
	if username == "" {
		return "", "", errors.New("account is required")
	}
	password, err := console.ReadPassword("校园网密码: ")
	if err != nil {
		return "", "", errors.New("password input cancelled")
	}
	if password == "" {
		return "", "", errors.New("password is required")
	}
	return username, password, nil
}
