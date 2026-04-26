package accounts

import "testing"

func TestHasVideoRemarkHint(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		note     string
		expected bool
	}{
		{name: "空备注", note: "", expected: false},
		{name: "普通邮箱备注", note: "alpha@example.com|Secret123", expected: false},
		{name: "中文视频提示", note: "视频可用账号", expected: true},
		{name: "英文视频提示", note: "video capable account", expected: true},
		{name: "模型名提示", note: "supports grok-imagine-1.0-video", expected: true},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			actual := HasVideoRemarkHint(testCase.note)
			if actual != testCase.expected {
				t.Fatalf("HasVideoRemarkHint(%q) = %v, want %v", testCase.note, actual, testCase.expected)
			}
		})
	}
}
