package k8s

import "strings"

// maxLabelValueLength is the Kubernetes limit for label (and label-like
// annotation) values: https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/#syntax-and-character-set
const maxLabelValueLength = 63

// SanitizeLabelValue converts an arbitrary, potentially free-text string
// (e.g. a human-entered application display name) into a value that is
// guaranteed to be a legal Kubernetes label value:
//
//   - Only ASCII letters, digits, '-', '_', and '.' are kept; everything
//     else (spaces, unicode, punctuation like '!' or '@', etc.) is dropped.
//   - The result must start and end with an alphanumeric character, so any
//     leading/trailing '-', '_', or '.' left after filtering is trimmed.
//   - The result is truncated to 63 characters (re-trimming any separator
//     left dangling at the new end).
//   - If nothing valid remains, "unknown" is returned rather than an empty
//     string (an empty label value is technically legal, but silently
//     dropping all identifying information is more likely to be a hidden
//     bug than an actual intent).
//
// This exists because free-text fields (an application's human-readable
// display name) must never be written directly into a label value: the
// Kubernetes API server rejects any label value that doesn't match this
// syntax, e.g. "Kaniko Source Proof" (contains spaces) is invalid. Prefer a
// pre-validated identifier (a slug or an ID) for labels, and if the
// human-readable name needs to be recoverable from the object at all, store
// it in an annotation instead (annotations allow arbitrary UTF-8 text).
func SanitizeLabelValue(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_' || r == '.':
			b.WriteRune(r)
		default:
			// Drop: spaces, unicode, and any other punctuation Kubernetes
			// label values don't allow.
		}
	}

	out := strings.Trim(b.String(), "-_.")
	if len(out) > maxLabelValueLength {
		out = strings.TrimRight(out[:maxLabelValueLength], "-_.")
	}
	if out == "" {
		return "unknown"
	}
	return out
}
