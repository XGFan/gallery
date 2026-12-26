package storage

import "testing"

func TestNormalizeRelPath(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "", want: ""},
		{raw: "/", want: ""},
		{raw: ".", want: ""},
		{raw: "..", want: ""},
		{raw: "/public/ok.jpg", want: "public/ok.jpg"},
		{raw: "public//./ok.jpg", want: "public/ok.jpg"},
		{raw: "/public/../excluded/marker.jpg", want: "excluded/marker.jpg"},
		{raw: "./excluded/", want: "excluded"},
		{raw: "a/b/", want: "a/b"},
	}

	for _, tt := range tests {
		if got := NormalizeRelPath(tt.raw); got != tt.want {
			t.Errorf("NormalizeRelPath(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestPathPolicy_IsAllowedAndIsExcluded(t *testing.T) {
	policy := NewPathPolicy([]string{"excluded", "./nested/private/", "", "/"})

	tests := []struct {
		name     string
		input    string
		excluded bool
		allowed  bool
	}{
		{name: "normal file", input: "public/ok.jpg", excluded: false, allowed: true},
		{name: "leading slash normal file", input: "/public/ok.jpg", excluded: false, allowed: true},
		{name: "exact excluded dir", input: "excluded", excluded: true, allowed: false},
		{name: "child of excluded dir", input: "excluded/marker.jpg", excluded: true, allowed: false},
		{name: "deep child of excluded dir", input: "excluded/sub/marker.jpg", excluded: true, allowed: false},
		{name: "nested excluded dir", input: "nested/private/secret.jpg", excluded: true, allowed: false},
		{name: "parent of nested excluded dir", input: "nested/public.jpg", excluded: false, allowed: true},
		{name: "prefix collision allowed", input: "excluded_public/ok.jpg", excluded: false, allowed: true},
		{name: "nested prefix collision allowed", input: "nested/private_public/ok.jpg", excluded: false, allowed: true},
		{name: "traversal into excluded", input: "/public/../excluded/marker.jpg", excluded: true, allowed: false},
		{name: "redundant slash excluded", input: "//excluded//./marker.jpg", excluded: true, allowed: false},
		{name: "dot hidden dir", input: ".hidden/marker.jpg", excluded: false, allowed: false},
		{name: "cache dir", input: ".cache/thumb.jpg", excluded: false, allowed: false},
		{name: "nested hidden dir", input: "public/.hidden/marker.jpg", excluded: false, allowed: false},
		{name: "at-prefixed dir", input: "public/@eaDir/marker.jpg", excluded: false, allowed: false},
		{name: "tilde-prefixed dir", input: "public/~temp/marker.jpg", excluded: false, allowed: false},
		{name: "hidden file name", input: "public/.secret.jpg", excluded: false, allowed: false},
		{name: "empty path", input: "", excluded: false, allowed: false},
		{name: "root slash", input: "/", excluded: false, allowed: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := policy.IsExcluded(tt.input); got != tt.excluded {
				t.Errorf("IsExcluded(%q) = %v, want %v", tt.input, got, tt.excluded)
			}
			if got := policy.IsAllowed(tt.input); got != tt.allowed {
				t.Errorf("IsAllowed(%q) = %v, want %v", tt.input, got, tt.allowed)
			}
		})
	}
}

func TestPathPolicy_NilSafe(t *testing.T) {
	var policy *PathPolicy
	if policy.IsExcluded("excluded/a.jpg") {
		t.Fatalf("nil policy should not exclude paths")
	}
	if !policy.IsAllowed("public/ok.jpg") {
		t.Fatalf("nil policy should allow normal path")
	}
	if policy.IsAllowed(".hidden/ok.jpg") {
		t.Fatalf("nil policy should still reject hidden path")
	}
}
