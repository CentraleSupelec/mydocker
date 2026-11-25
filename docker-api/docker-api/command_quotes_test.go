package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A course command is split into the arguments of the lab process. A word that is one whole
// single-quoted string ('...', nothing before or after it) gives its content byte for byte,
// without the quotes. Every other word keeps the rule of TestCommandToParts: a word that is one
// whole double-quoted string loses its quotes, a word mixing quoted and unquoted parts is passed
// as written, quotes included. Nothing is expanded: there is no shell.

// Seen on a production course: sh -c '...' reached sh as one argument that still
// started and ended with a single quote, and the task exited 127 on every restart.
func TestCommandToPartsShCSingleQuotedScriptLosesItsQuotes(t *testing.T) {
	command := `sh -c 'mkdir -p "$HOME/TP1"; cp -n /opt/tp1/* "$HOME/TP1/"; exec jupyter lab --ServerApp.root_dir="$HOME"'`

	parts := commandToParts(command)

	assert.Equal(t, []string{
		"sh",
		"-c",
		`mkdir -p "$HOME/TP1"; cp -n /opt/tp1/* "$HOME/TP1/"; exec jupyter lab --ServerApp.root_dir="$HOME"`,
	}, parts)
}

// Guard, green today: the double-quoted form the teacher used as a workaround keeps working.
func TestCommandToPartsShCDoubleQuotedScriptLosesItsQuotes(t *testing.T) {
	command := `sh -c "mkdir -p $HOME/TP1; exec jupyter lab --ServerApp.root_dir=$HOME"`

	parts := commandToParts(command)

	assert.Equal(t, []string{"sh", "-c", "mkdir -p $HOME/TP1; exec jupyter lab --ServerApp.root_dir=$HOME"}, parts)
}

// Guard, green today: a single-quoted value joined to an option is not a whole single-quoted
// word, so it is passed as written, quotes included.
func TestCommandToPartsOptionWithASingleQuotedValueKeepsItsQuotes(t *testing.T) {
	command := `prog --opt='a b' --other`

	parts := commandToParts(command)

	assert.Equal(t, []string{"prog", "--opt='a b'", "--other"}, parts)
}

// The placeholders are replaced in the command text before the split (create, container.go).
// A replaced value inside single quotes reaches the lab unchanged, with the double quotes
// around it that belong to the inner script.
func TestCommandToPartsPasswordInsideSingleQuotesKeepsItsValue(t *testing.T) {
	template := `sh -c 'exec jupyter lab --IdentityProvider.token="{{PASSWORD}}" --ServerApp.base_url=/{{USERNAME}}'`

	passwords := []string{"xTz31oi3eQ"}
	for i := 0; i < 50; i++ {
		passwords = append(passwords, randPassword(containerPasswordLength))
	}
	for _, password := range passwords {
		command := strings.Replace(template, "{{USERNAME}}", "friendly_cat", -1)
		command = strings.Replace(command, "{{PASSWORD}}", password, -1)

		parts := commandToParts(command)

		assert.Equal(t, []string{
			"sh",
			"-c",
			`exec jupyter lab --IdentityProvider.token="` + password + `" --ServerApp.base_url=/friendly_cat`,
		}, parts, password)
	}
}

// Inside single quotes nothing is special: dollar, double quote, backslash and braces stay.
func TestCommandToPartsSingleQuotedContentIsKeptAsItIs(t *testing.T) {
	command := `printf '$HOME "x" \n $(id) ${T} {{x}}'`

	parts := commandToParts(command)

	assert.Equal(t, []string{"printf", `$HOME "x" \n $(id) ${T} {{x}}`}, parts)
}

// A word of two single quotes alone is an empty argument; joined to an option they are passed
// as written.
func TestCommandToPartsEmptySingleQuotesFollowTheWordShape(t *testing.T) {
	command := `prog --token='' ''`

	parts := commandToParts(command)

	assert.Equal(t, []string{"prog", "--token=''", ""}, parts)
}

// A whole "" word is an empty argument, as any whole double-quoted word loses its quotes; ""
// joined to an option is passed as written, as -v="h" is. On the start state both panic (index
// out of range in wordPartToPosition); NotPanics keeps the panic inside this test.
func TestCommandToPartsEmptyDoubleQuotesFollowTheWordShape(t *testing.T) {
	cases := map[string][]string{
		`prog --token="" x`: {"prog", `--token=""`, "x"},
		`prog "" x`:         {"prog", "", "x"},
	}
	for command, expected := range cases {
		var parts []string
		assert.NotPanics(t, func() { parts = commandToParts(command) }, command)
		assert.Equal(t, expected, parts, command)
	}
}

// Guard, green today: a word mixing single-quoted, double-quoted and unquoted parts is passed
// as written.
func TestCommandToPartsMixedWordKeepsItsQuotes(t *testing.T) {
	command := `prog --opt='a'"b"c'd e' last`

	parts := commandToParts(command)

	assert.Equal(t, []string{"prog", `--opt='a'"b"c'd e'`, "last"}, parts)
}
