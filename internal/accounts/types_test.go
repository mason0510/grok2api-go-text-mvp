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
