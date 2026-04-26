package main

import (
	"testing"
	"time"

	"github.com/houzi/grok2api-go-text-mvp/internal/accounts"
)

func TestNormalizeProbeConcurrency(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    int
		expected int
	}{
		{name: "零值回退到串行", input: 0, expected: 1},
		{name: "负数回退到串行", input: -3, expected: 1},
		{name: "单并发保持不变", input: 1, expected: 1},
		{name: "双并发保持不变", input: 2, expected: 2},
		{name: "超过上限自动钳制", input: 9, expected: 2},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			actual := normalizeProbeConcurrency(testCase.input)
			if actual != testCase.expected {
				t.Fatalf("normalizeProbeConcurrency(%d) = %d, want %d", testCase.input, actual, testCase.expected)
			}
		})
	}
}

func TestRunProbeBatchWithRunnerKeepsInputOrder(t *testing.T) {
	t.Parallel()

	batch := []accounts.Account{
		{ID: "1", Name: "slow-first"},
		{ID: "2", Name: "fast-second"},
	}

	results := runProbeBatchWithRunner(batch, func(account accounts.Account) probeOutputResult {
		if account.Name == "slow-first" {
			time.Sleep(30 * time.Millisecond)
		}
		return probeOutputResult{
			AccountID: account.ID,
			Name:      account.Name,
		}
	})

	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2", len(results))
	}
	if results[0].Name != "slow-first" {
		t.Fatalf("results[0].Name = %q, want %q", results[0].Name, "slow-first")
	}
	if results[1].Name != "fast-second" {
		t.Fatalf("results[1].Name = %q, want %q", results[1].Name, "fast-second")
	}
}
