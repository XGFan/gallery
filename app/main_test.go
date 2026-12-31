package main

import (
	"errors"
	"gallery/config"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/gin-gonic/gin"
)

func withLoadConfigStubs(t *testing.T, locate func(path string) ([]byte, error), unmarshal func(in []byte, out interface{}) error) {
	t.Helper()
	originalLocateAndRead := locateAndRead
	originalUnmarshalYAML := unmarshalYAML
	locateAndRead = locate
	unmarshalYAML = unmarshal
	t.Cleanup(func() {
		locateAndRead = originalLocateAndRead
		unmarshalYAML = originalUnmarshalYAML
	})
}

func TestLoadConfig_FileMissingFallsBackWithoutMutation(t *testing.T) {
	conf := &config.GalleryConfig{Port: 9090}
	withLoadConfigStubs(t,
		func(path string) ([]byte, error) {
			if path != "gallery.yaml" {
				t.Fatalf("expected gallery.yaml path, got %q", path)
			}
			return nil, os.ErrNotExist
		},
		func(in []byte, out interface{}) error {
			t.Fatal("unmarshal should not be called for locate error")
			return nil
		},
	)

	loadConfig(conf)

	if conf.Port != 9090 {
		t.Fatalf("expected config unchanged on fallback, got port=%d", conf.Port)
	}
}

func TestLoadConfig_ParseFailureFallsBackWithoutMutation(t *testing.T) {
	conf := &config.GalleryConfig{Port: 7777}
	withLoadConfigStubs(t,
		func(path string) ([]byte, error) {
			return []byte("invalid"), nil
		},
		func(in []byte, out interface{}) error {
			return errors.New("bad yaml")
		},
	)

	loadConfig(conf)

	if conf.Port != 7777 {
		t.Fatalf("expected config unchanged on parse fallback, got port=%d", conf.Port)
	}
}

func TestLoadConfig_IgnoresUnknownYAMLFields(t *testing.T) {
	conf := &config.GalleryConfig{}
	withLoadConfigStubs(t,
		func(path string) ([]byte, error) {
			return []byte("port: 8123\nthumbnail_processor: AUTO\ncache: /tmp/gallery-cache\n"), nil
		},
		unmarshalYAML,
	)

	loadConfig(conf)

	if conf.Port != 8123 {
		t.Fatalf("expected port 8123, got %d", conf.Port)
	}
	if conf.Cache != "/tmp/gallery-cache" {
		t.Fatalf("expected cache /tmp/gallery-cache, got %q", conf.Cache)
	}
}

func TestLoadConfig_ParsesCORSAllowedOrigins(t *testing.T) {
	conf := &config.GalleryConfig{}
	withLoadConfigStubs(t,
		func(path string) ([]byte, error) {
			return []byte("port: 8123\ncors_allowed_origins:\n  - https://gallery.lan\n  - http://localhost:3000\n"), nil
		},
		unmarshalYAML,
	)

	loadConfig(conf)

	want := []string{"https://gallery.lan", "http://localhost:3000"}
	if !reflect.DeepEqual(conf.CORSAllowedOrigins, want) {
		t.Fatalf("expected cors_allowed_origins %v, got %v", want, conf.CORSAllowedOrigins)
	}
}

func assertNoCORSHeaders(t *testing.T, headers http.Header) {
	t.Helper()
	for _, h := range []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Methods",
		"Access-Control-Allow-Headers",
	} {
		if got := headers.Get(h); got != "" {
			t.Fatalf("expected no %s header, got %q", h, got)
		}
	}
}

func TestCorsMiddleware_DefaultDenyOmitsCORSHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(corsMiddleware(nil))
	r.Any("/api/test", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	t.Run("GET with untrusted origin continues without CORS headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		req.Header.Set("Origin", "https://untrusted.example")
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.Code)
		}
		if got := resp.Header().Get("Server"); got != "SAIO" {
			t.Fatalf("expected Server header SAIO, got %q", got)
		}
		assertNoCORSHeaders(t, resp.Header())
	})

	t.Run("GET without origin continues without CORS headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.Code)
		}
		assertNoCORSHeaders(t, resp.Header())
	})

	t.Run("OPTIONS with untrusted origin rejects preflight", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/test", nil)
		req.Header.Set("Origin", "https://untrusted.example")
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusForbidden {
			t.Fatalf("expected status 403 for untrusted OPTIONS preflight, got %d", resp.Code)
		}
		assertNoCORSHeaders(t, resp.Header())
	})

	t.Run("OPTIONS without origin does not grant preflight", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/test", nil)
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code == http.StatusNoContent {
			t.Fatalf("expected OPTIONS without Origin not to short-circuit with 204")
		}
		assertNoCORSHeaders(t, resp.Header())
	})
}

func TestCorsMiddleware_AllowlistedOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(corsMiddleware([]string{"https://gallery.lan"}))
	r.Any("/api/test", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	t.Run("OPTIONS with allowed origin short-circuits with exact origin and Vary", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/test", nil)
		req.Header.Set("Origin", "https://gallery.lan")
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusNoContent {
			t.Fatalf("expected status 204 for allowed OPTIONS preflight, got %d", resp.Code)
		}
		if got := resp.Header().Get("Server"); got != "SAIO" {
			t.Fatalf("expected Server header SAIO, got %q", got)
		}
		if got := resp.Header().Get("Access-Control-Allow-Origin"); got != "https://gallery.lan" {
			t.Fatalf("expected Access-Control-Allow-Origin https://gallery.lan, got %q", got)
		}
		if got := resp.Header().Get("Vary"); got != "Origin" {
			t.Fatalf("expected Vary Origin, got %q", got)
		}
		if got := resp.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, OPTIONS" {
			t.Fatalf("expected Access-Control-Allow-Methods header, got %q", got)
		}
		if got := resp.Header().Get("Access-Control-Allow-Headers"); got != "Origin, Content-Type" {
			t.Fatalf("expected Access-Control-Allow-Headers header, got %q", got)
		}
	})

	t.Run("GET with allowed origin echoes exact origin and Vary", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		req.Header.Set("Origin", "https://gallery.lan")
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.Code)
		}
		if got := resp.Header().Get("Access-Control-Allow-Origin"); got != "https://gallery.lan" {
			t.Fatalf("expected Access-Control-Allow-Origin https://gallery.lan, got %q", got)
		}
		if got := resp.Header().Get("Vary"); got != "Origin" {
			t.Fatalf("expected Vary Origin, got %q", got)
		}
	})

	t.Run("GET with untrusted origin omits CORS headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		req.Header.Set("Origin", "https://untrusted.example")
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", resp.Code)
		}
		assertNoCORSHeaders(t, resp.Header())
	})

	t.Run("OPTIONS with untrusted origin rejects preflight", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/api/test", nil)
		req.Header.Set("Origin", "https://gallery.lan.evil.example")
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusForbidden {
			t.Fatalf("expected status 403 for untrusted OPTIONS, got %d", resp.Code)
		}
		assertNoCORSHeaders(t, resp.Header())
	})
}

func TestCorsMiddleware_RejectsWildcardConfigEntry(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(corsMiddleware([]string{"*"}))
	r.GET("/api/test", func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	for _, origin := range []string{"*", "https://untrusted.example"} {
		req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
		req.Header.Set("Origin", origin)
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, req)

		if resp.Code != http.StatusOK {
			t.Fatalf("origin %q: expected status 200, got %d", origin, resp.Code)
		}
		assertNoCORSHeaders(t, resp.Header())
	}
}

func TestBrowserCommand_SelectsCommandByOS(t *testing.T) {
	url := "http://localhost:8080/"
	tests := []struct {
		name        string
		goos        string
		wantCommand string
		wantArgs    []string
		wantOK      bool
	}{
		{
			name:        "linux",
			goos:        "linux",
			wantCommand: "xdg-open",
			wantArgs:    []string{url},
			wantOK:      true,
		},
		{
			name:        "windows",
			goos:        "windows",
			wantCommand: "rundll32",
			wantArgs:    []string{"url.dll,FileProtocolHandler", url},
			wantOK:      true,
		},
		{
			name:        "darwin",
			goos:        "darwin",
			wantCommand: "open",
			wantArgs:    []string{url},
			wantOK:      true,
		},
		{
			name:        "unknown os",
			goos:        "plan9",
			wantCommand: "",
			wantArgs:    nil,
			wantOK:      false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotCommand, gotArgs, gotOK := browserCommand(tc.goos, url)
			if gotOK != tc.wantOK {
				t.Fatalf("expected ok=%v, got %v", tc.wantOK, gotOK)
			}
			if gotCommand != tc.wantCommand {
				t.Fatalf("expected command %q, got %q", tc.wantCommand, gotCommand)
			}
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Fatalf("expected args %v, got %v", tc.wantArgs, gotArgs)
			}
		})
	}
}
