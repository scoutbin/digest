package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
)

const repoPath = "/Users/mvdlei/code/scoutbin"

var wrappers = map[string]bool{
	"time": true, "sudo": true, "env": true, "nohup": true, "exec": true, "command": true,
	"xargs": true, "builtin": true, "then": true, "do": true, "else": true, "if": true, "while": true, "!": true,
}

type toolUse struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

type transcriptLine struct {
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// toolUses returns the tool calls of a Claude Code JSONL transcript, skipping
// lines that do not parse.
func toolUses(r io.Reader) ([]toolUse, error) {
	var uses []toolUse
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		var tl transcriptLine
		var items []struct {
			Type string `json:"type"`
			toolUse
		}
		if json.Unmarshal(line, &tl) == nil && json.Unmarshal(tl.Message.Content, &items) == nil {
			for _, it := range items {
				if it.Type == "tool_use" {
					uses = append(uses, it.toolUse)
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return uses, nil
		}
		if err != nil {
			return uses, err
		}
	}
}

// invokesDigest reports whether any command word of the shell command is digest.
func invokesDigest(cmd string, depth int) bool {
	segments := strings.FieldsFunc(cmd, func(r rune) bool { return strings.ContainsRune(";&|()`\n", r) })
	for _, seg := range segments {
		words := strings.Fields(seg)
		for i, word := range words {
			word = strings.Trim(word, `"'{}`)
			if wrappers[word] || strings.Contains(word, "=") && !strings.Contains(word, "/") {
				continue
			}
			if path.Base(word) == "digest" {
				return true
			}
			if depth < 3 && (word == "sh" || word == "bash" || word == "zsh") {
				for j := i + 1; j < len(words)-1; j++ {
					if words[j] == "-c" {
						return invokesDigest(strings.Join(words[j+1:], " "), depth+1)
					}
				}
			}
			break
		}
	}
	return false
}

// violations returns the rule breaches found in a transcript.
func violations(r io.Reader, arm, truthPath string) ([]string, error) {
	uses, err := toolUses(r)
	if err != nil {
		return nil, err
	}
	var out []string
	add := func(s string) {
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	forbidden := []string{repoPath, "test/bench"}
	if truthPath != "" {
		forbidden = append(forbidden, truthPath, path.Base(truthPath))
	}
	for _, u := range uses {
		if u.Name == "Agent" || u.Name == "Task" {
			add("used the " + u.Name + " tool")
		}
		input := string(u.Input)
		for _, f := range forbidden {
			if strings.Contains(input, f) {
				add("tool input references " + f)
			}
		}
		if arm == "without" && u.Name == "Bash" {
			var in struct {
				Command string `json:"command"`
			}
			if json.Unmarshal(u.Input, &in) == nil && invokesDigest(in.Command, 0) {
				add("ran digest in the without arm")
			}
		}
	}
	return out, nil
}
