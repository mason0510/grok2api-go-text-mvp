package accounts

import "testing"

func TestIsPaidVideoPool(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		pool string
		want bool
	}{
		{name: "ssoSuper 可用于视频", pool: "ssoSuper", want: true},
		{name: "SuperGrok 可用于视频", pool: "SuperGrok", want: true},
		{name: "paid 可用于视频", pool: "paid", want: true},
		{name: "ssoBasic 不可用于视频", pool: "ssoBasic", want: false},
		{name: "free 不可用于视频", pool: "free", want: false},
		{name: "basic paid 冲突时按不可用处理", pool: "basic-paid", want: false},
		{name: "空池不可用于视频", pool: "", want: false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsPaidVideoPool(tc.pool); got != tc.want {
				t.Fatalf("IsPaidVideoPool(%q) = %v, want %v", tc.pool, got, tc.want)
			}
		})
	}
}

func TestIsVideoCapabilityFailure(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		httpStatus int
		message    string
		want       bool
	}{
		{name: "直接 429 视为视频能力异常", httpStatus: 429, want: true},
		{name: "旧网关外层 502 内层 429 视为视频能力异常", httpStatus: 502, message: `{"error":{"message":"AppChatReverse: Chat failed, 429"}}`, want: true},
		{name: "quota 视为视频能力异常", httpStatus: 502, message: "video quota exceeded", want: true},
		{name: "unsupported 视为视频能力异常", httpStatus: 400, message: "unsupported video generation", want: true},
		{name: "普通 500 不视为账号视频权益异常", httpStatus: 500, message: "upstream timeout", want: false},
		{name: "空错误不视为账号视频权益异常", httpStatus: 502, message: "", want: false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := IsVideoCapabilityFailure(tc.httpStatus, tc.message); got != tc.want {
				t.Fatalf("IsVideoCapabilityFailure(%d, %q) = %v, want %v", tc.httpStatus, tc.message, got, tc.want)
			}
		})
	}
}

func TestResolveVideoAllowedAccountNames(t *testing.T) {
	t.Parallel()

	got := resolveVideoAllowedAccountNames([]string{" ssosuper-01-arshtierardi83 ", "", "ssosuper-05-gravoi.rokel62", "ssosuper-01-arshtierardi83"})
	want := []string{"ssosuper-01-arshtierardi83", "ssosuper-05-gravoi.rokel62"}
	if len(got) != len(want) {
		t.Fatalf("resolveVideoAllowedAccountNames length = %d, want %d: %#v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("resolveVideoAllowedAccountNames[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestResolveVideoAllowedAccountNamesFailClosed(t *testing.T) {
	t.Parallel()

	if got := resolveVideoAllowedAccountNames(); len(got) != 0 {
		t.Fatalf("resolveVideoAllowedAccountNames() = %#v, want empty", got)
	}
	if got := resolveVideoAllowedAccountNames([]string{"", "   "}); len(got) != 0 {
		t.Fatalf("resolveVideoAllowedAccountNames(blank) = %#v, want empty", got)
	}
}
