package main

import "testing"

// TestFindDuplicateSeries guards the /metrics duplicate-series check used by
// the smoke test's "gateway /metrics returns 200 with no duplicate series"
// step, since a false negative there would silently hide a real regression.
func TestFindDuplicateSeries(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{
			name: "no duplicates",
			body: "# HELP http_requests_total total requests\n" +
				"# TYPE http_requests_total counter\n" +
				"http_requests_total{method=\"GET\",status=\"200\"} 42\n" +
				"http_requests_total{method=\"POST\",status=\"200\"} 7\n",
			want: 0,
		},
		{
			name: "exact duplicate series (same name+labels reported twice)",
			body: "http_requests_total{method=\"GET\",status=\"200\"} 42\n" +
				"http_requests_total{method=\"GET\",status=\"200\"} 43\n",
			want: 1,
		},
		{
			name: "same metric name, different labels is not a duplicate",
			body: "http_requests_total{method=\"GET\"} 1\n" +
				"http_requests_total{method=\"POST\"} 1\n",
			want: 0,
		},
		{
			name: "comments and blank lines are ignored",
			body: "# HELP x x\n\n# TYPE x counter\nx 1\n\nx 1\n",
			want: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := findDuplicateSeries(tc.body)
			if len(got) != tc.want {
				t.Fatalf("findDuplicateSeries(%q) = %v (len %d), want len %d", tc.name, got, len(got), tc.want)
			}
		})
	}
}

// TestCountNonEmptyLines guards the kubectl-output line counter used to
// cross-check the pod-inventory API's pod count against live kubectl output
// in the "cluster pods count equals kubectl get pods -A" step.
func TestCountNonEmptyLines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"empty", "", 0},
		{"single line no trailing newline", "ns pod-a Running", 1},
		{"multiple lines with trailing newline", "ns pod-a Running\nns pod-b Running\n", 2},
		{"blank lines are not counted", "ns pod-a Running\n\n\nns pod-b Running\n", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := countNonEmptyLines(tc.in); got != tc.want {
				t.Fatalf("countNonEmptyLines(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}
