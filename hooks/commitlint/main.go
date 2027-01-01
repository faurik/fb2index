// Command commitlint validates conventional commit messages, the format
// git-cliff groups the changelog by. It is used both as a local
// commit-msg hook (.githooks/commit-msg) and as a CI check over a
// push/PR range, so the same rules apply everywhere.
//
// Usage:
//
//	commitlint FILE      validate the message stored in FILE
//	commitlint REV...    validate the message of each git revision
//
// A message is valid when its first line is either
//
//	type(optional scope)!: subject
//
// with type one of feat, fix, perf, refactor, revert, test, docs,
// build, chore, ci, style, or one of the exempt prefixes produced by
// git itself (Merge, Revert, fixup!, squash!).
package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var msgRe = regexp.MustCompile(
	`^(feat|fix|perf|refactor|revert|test|docs|build|chore|ci|style)` +
		`(\([a-zA-Z0-9._/-]+\))?(!)?: \S.*$`)

var exemptPrefixes = []string{
	"Merge ", "Revert ", "Revert\"", "fixup! ", "squash! ",
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: commitlint FILE|REV...")
		os.Exit(2)
	}

	bad := 0
	for _, arg := range args {
		msg, err := message(arg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commitlint: %s: %v\n", arg, err)
			bad++
			continue
		}
		subject := subjectLine(msg)
		if err := validate(subject); err != nil {
			fmt.Fprintf(os.Stderr,
				"commitlint: %s: %v\n  message: %q\n  expected: type(scope)!: subject, e.g. \"fix(api): handle empty index\"\n",
				arg, err, subject)
			bad++
		}
	}
	if bad > 0 {
		fmt.Fprintf(os.Stderr, "commitlint: %d of %d message(s) rejected\n", bad, len(args))
		os.Exit(1)
	}
}

// message returns the raw commit message: FILE when arg names an
// existing file, otherwise the message of git revision arg.
func message(arg string) (string, error) {
	// arg comes from the command line by design (a message file or a
	// git revision), so gosec's taint findings do not apply here.
	if fi, err := os.Stat(arg); err == nil && !fi.IsDir() { //nolint:gosec
		b, err := os.ReadFile(arg) //nolint:gosec
		return string(b), err
	}
	out, err := exec.Command("git", "log", "-1", "--format=%B", arg).Output() //nolint:gosec
	if err != nil {
		return "", fmt.Errorf("not a file and not a git revision: %s", arg)
	}
	return string(out), nil
}

// subjectLine picks the first non-empty line that is not a comment,
// dropping the body and any # comments from a COMMIT_EDITMSG file.
func subjectLine(msg string) string {
	for _, line := range strings.Split(msg, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		return trimmed
	}
	return ""
}

func validate(subject string) error {
	if subject == "" {
		return fmt.Errorf("empty commit message")
	}
	for _, p := range exemptPrefixes {
		if strings.HasPrefix(subject, p) {
			return nil
		}
	}
	if msgRe.MatchString(subject) {
		return nil
	}
	return fmt.Errorf("not a conventional commit message")
}
