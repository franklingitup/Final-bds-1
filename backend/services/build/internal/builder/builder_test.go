package builder

import (
	"testing"
)

func TestSSHURLToHTTPS(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "GitHub SSH URL",
			input: "git@github.com:owner/repo.git",
			want:  "https://github.com/owner/repo.git",
		},
		{
			name:  "GitLab SSH URL",
			input: "git@gitlab.com:group/subgroup/repo.git",
			want:  "https://gitlab.com/group/subgroup/repo.git",
		},
		{
			name:    "malformed — no colon",
			input:   "git@github.com-no-colon",
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sshURLToHTTPS(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInjectTokenIntoURL(t *testing.T) {
	token := "ghp_testtoken123"

	tests := []struct {
		name    string
		gitURL  string
		token   string
		want    string
		wantErr bool
	}{
		{
			name:   "HTTPS URL gets token injected",
			gitURL: "https://github.com/owner/repo.git",
			token:  token,
			want:   "https://x-access-token:ghp_testtoken123@github.com/owner/repo.git",
		},
		{
			// Core regression: PAT-authenticated repo stored with SSH URL must be
			// converted to HTTPS with token, not cloned over SSH (which has no key).
			name:   "SSH URL converted to HTTPS and token injected",
			gitURL: "git@github.com:owner/bds-test-private.git",
			token:  token,
			want:   "https://x-access-token:ghp_testtoken123@github.com/owner/bds-test-private.git",
		},
		{
			name:   "SSH URL with subdomain",
			gitURL: "git@gitlab.com:group/repo.git",
			token:  token,
			want:   "https://x-access-token:ghp_testtoken123@gitlab.com/group/repo.git",
		},
		{
			name:   "HTTPS URL without .git suffix",
			gitURL: "https://github.com/owner/repo",
			token:  token,
			want:   "https://x-access-token:ghp_testtoken123@github.com/owner/repo",
		},
		{
			name:   "non-HTTPS non-SSH URL is left unchanged",
			gitURL: "http://internal.example.com/repo.git",
			token:  token,
			want:   "http://internal.example.com/repo.git",
		},
		{
			name:    "malformed SSH URL returns error",
			gitURL:  "git@github.com-no-colon",
			token:   token,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := injectTokenIntoURL(tc.gitURL, tc.token)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
