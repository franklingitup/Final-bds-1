package k8s

import (
	"strings"
	"testing"
)

func TestSanitizeLabelValue(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "already valid slug is unchanged",
			in:   "kaniko-source-proof",
			want: "kaniko-source-proof",
		},
		{
			name: "spaces are stripped, not replaced with a separator",
			in:   "Kaniko Source Proof",
			want: "KanikoSourceProof",
		},
		{
			name: "unicode characters are dropped",
			in:   "caf\u00e9-d\u00e9ploy-\u65e5\u672c", // "café-déploy-日本"
			want: "caf-dploy",
		},
		{
			name: "leading punctuation is trimmed",
			in:   "--my-app",
			want: "my-app",
		},
		{
			name: "trailing punctuation is trimmed",
			in:   "my-app..",
			want: "my-app",
		},
		{
			name: "leading and trailing punctuation mixed with internal separators survives",
			in:   "_.my_app-name.-",
			want: "my_app-name",
		},
		{
			name: "only invalid characters yields the unknown fallback",
			in:   "!!! @@@ ###",
			want: "unknown",
		},
		{
			name: "empty string yields the unknown fallback",
			in:   "",
			want: "unknown",
		},
		{
			name: "whitespace-only string yields the unknown fallback",
			in:   "   ",
			want: "unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeLabelValue(tc.in)
			if got != tc.want {
				t.Fatalf("SanitizeLabelValue(%q) = %q, want %q", tc.in, got, tc.want)
			}
			assertValidLabelValue(t, got)
		})
	}
}

func TestSanitizeLabelValue_LengthOver63(t *testing.T) {
	// 80 'a's: longer than the 63-character Kubernetes label value limit.
	in := strings.Repeat("a", 80)
	got := SanitizeLabelValue(in)
	if len(got) > maxLabelValueLength {
		t.Fatalf("SanitizeLabelValue returned %d characters, want <= %d", len(got), maxLabelValueLength)
	}
	if len(got) != maxLabelValueLength {
		t.Fatalf("SanitizeLabelValue(%d 'a's) = %d chars, want exactly %d (no reason to trim further)", len(in), len(got), maxLabelValueLength)
	}
	assertValidLabelValue(t, got)
}

func TestSanitizeLabelValue_LengthOver63WithTrailingSeparatorAtCutPoint(t *testing.T) {
	// Construct a string where character 64 (index 63, the truncation point)
	// is a separator, so truncation must re-trim the dangling separator left
	// at the new end instead of leaving an invalid trailing '-'.
	in := strings.Repeat("a", 63) + "-" + strings.Repeat("b", 20)
	got := SanitizeLabelValue(in)
	if len(got) > maxLabelValueLength {
		t.Fatalf("SanitizeLabelValue returned %d characters, want <= %d", len(got), maxLabelValueLength)
	}
	if strings.HasSuffix(got, "-") {
		t.Fatalf("SanitizeLabelValue(%q) = %q, must not end with a separator after truncation", in, got)
	}
	assertValidLabelValue(t, got)
}

func TestSanitizeLabelValue_Idempotent(t *testing.T) {
	// Applying the sanitizer twice must be a no-op the second time, since the
	// Deployment and Service for the same application must compute the exact
	// same "app" selector value independently (see ApplyDeployment/ApplyService).
	inputs := []string{"Kaniko Source Proof", "my-app", "!!!broken!!!", strings.Repeat("x", 100)}
	for _, in := range inputs {
		once := SanitizeLabelValue(in)
		twice := SanitizeLabelValue(once)
		if once != twice {
			t.Fatalf("SanitizeLabelValue not idempotent for %q: first=%q second=%q", in, once, twice)
		}
	}
}

// assertValidLabelValue checks a value against the real Kubernetes label
// value syntax rule: optional, and if non-empty must start and end with an
// alphanumeric character, with only [-_.A-Za-z0-9] in between, max 63 chars.
func assertValidLabelValue(t *testing.T, v string) {
	t.Helper()
	if len(v) > maxLabelValueLength {
		t.Fatalf("value %q exceeds max label value length %d", v, maxLabelValueLength)
	}
	if v == "" {
		return
	}
	isAlnum := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
	}
	if !isAlnum(v[0]) || !isAlnum(v[len(v)-1]) {
		t.Fatalf("value %q must start and end with an alphanumeric character", v)
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if !isAlnum(c) && c != '-' && c != '_' && c != '.' {
			t.Fatalf("value %q contains illegal character %q", v, string(c))
		}
	}
}
