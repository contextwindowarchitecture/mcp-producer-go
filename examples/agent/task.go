package main

import "strings"

// task is the question the model is asked and the strings a correct answer
// contains. The check is on the answer's text, after the loop ends; whether
// the model passes is a finding, not a condition of the run.
type task struct {
	Text   string   `json:"text"`
	Expect []string `json:"expect"`
}

// checkResult is the check in run.json.
type checkResult struct {
	Pass    bool     `json:"pass"`
	Missing []string `json:"missing"`
}

func (t task) check(answer string) checkResult {
	res := checkResult{Pass: true, Missing: []string{}}
	for _, want := range t.Expect {
		if !strings.Contains(answer, want) {
			res.Pass = false
			res.Missing = append(res.Missing, want)
		}
	}
	return res
}

// defaultTask asks about this repository's own conformance cases, answered
// from the files through the filesystem server, and about a commit, answered
// through the git server. The expected strings are the case ids and the
// short hash of the commit.
var defaultTask = task{
	Text: "In the checkout you have tools for, each directory under conformance/cases holds a case.json with an id, a rules list and a description. " +
		"Which cases list rule R-15? For each, give the case id and its description word for word. " +
		"Then, from the commit history, give the hash of the commit whose subject says it added per-tool token budgets. " +
		"Answer in plain text once you have what you need.",
	Expect: []string{"call-structured-content", "tool-proposal-canonical", "tool-proposal-hash-changed", "6463f79"},
}
