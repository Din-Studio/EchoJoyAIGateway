package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gpt-load/internal/catalog"
)

func TestUpdateReplaceSingleProviderPreservesOthers(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	initial := `{
  "jev": {
    "id": "jev",
    "name": "TypeSafe Jev",
    "api": "https://api.typesafe.ai/v1",
    "npm": "@typesafe-ai/sdk",
    "models": {
      "jev-1.13.0": {
        "id": "jev-1.13.0",
        "name": "Jev 1.13",
        "cost": {
          "input": 0.042,
          "output": 0
        }
      }
    }
  },
  "volcengine": {
    "id": "volcengine",
    "name": "Volcengine Ark",
    "api": "",
    "npm": null,
    "models": {
      "old-model": {
        "id": "old-model",
        "name": "Old Model"
      }
    }
  }
}
`
	if err := os.WriteFile(target, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	upstream := `{
  "volcengine": {
    "id": "volcengine",
    "name": "Volcengine Ark",
    "api": "https://ark.cn-beijing.volces.com/api/v3",
    "npm": "@ai-sdk/openai-compatible",
    "env": ["ARK_API_KEY"],
    "models": {
      "new-model": {
        "id": "new-model",
        "name": "New Model",
        "cost": {
          "input": 0.47499,
          "output": 2.37494
        }
      }
    }
  },
  "other": {
    "id": "other",
    "name": "Other Provider",
    "models": {
      "other-m": {
        "id": "other-m",
        "name": "Other Model"
      }
    }
  }
}`
	source := filepath.Join(dir, "upstream.json")
	if err := os.WriteFile(source, []byte(upstream), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	err := run([]string{"-provider", "volcengine", "-source", source, "-target", target}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run() error = %v; stderr=%s", err, stderr.String())
	}

	updated, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := catalog.Parse(bytes.NewReader(updated))
	if err != nil {
		t.Fatalf("catalog.Parse() error = %v\n%s", err, updated)
	}
	if _, ok := snapshot.Providers["jev"]; !ok {
		t.Fatal("missing untouched provider jev")
	}
	if _, ok := snapshot.Providers["other"]; ok {
		t.Fatal("unexpected provider other was added")
	}
	volc := snapshot.Providers["volcengine"]
	if _, ok := volc.Models["old-model"]; ok {
		t.Fatal("old-model should have been replaced")
	}
	if _, ok := volc.Models["new-model"]; !ok {
		t.Fatal("new-model should be present")
	}
	if !strings.Contains(stdout.String(), "removed=1") || !strings.Contains(stdout.String(), "added=1") {
		t.Fatalf("unexpected stdout summary:\n%s", stdout.String())
	}
}

func TestUpdateMergePreservesLocalModels(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	initial := `{
  "openrouter": {
    "id": "openrouter",
    "name": "OpenRouter",
    "api": "https://openrouter.ai/api/v1",
    "npm": "@openrouter/sdk",
    "models": {
      "typesafe/jev-1.13": {
        "id": "typesafe/jev-1.13",
        "name": "TypeSafe: Jev 1.13",
        "cost": {
          "input": 0.042,
          "output": 0
        }
      },
      "shared-model": {
        "id": "shared-model",
        "name": "Old Shared",
        "cost": {
          "input": 1,
          "output": 2
        }
      }
    }
  }
}
`
	if err := os.WriteFile(target, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	upstream := `{
  "openrouter": {
    "id": "openrouter",
    "name": "OpenRouter",
    "models": {
      "shared-model": {
        "id": "shared-model",
        "name": "New Shared",
        "cost": {
          "input": 1.5,
          "output": 3
        }
      },
      "added-model": {
        "id": "added-model",
        "name": "Added Model",
        "cost": {
          "input": 0.5,
          "output": 1
        }
      }
    }
  }
}`
	source := filepath.Join(dir, "upstream.json")
	if err := os.WriteFile(source, []byte(upstream), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	err := run([]string{"-provider", "openrouter", "-mode", "merge", "-source", source, "-target", target}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	updated, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := catalog.Parse(bytes.NewReader(updated))
	if err != nil {
		t.Fatalf("catalog.Parse() error = %v", err)
	}
	or := snapshot.Providers["openrouter"]
	if len(or.Models) != 3 {
		t.Fatalf("openrouter model count = %d, want 3", len(or.Models))
	}
	if _, ok := or.Models["typesafe/jev-1.13"]; !ok {
		t.Fatal("local-only model typesafe/jev-1.13 was removed in merge mode")
	}
	if got := or.Models["shared-model"].Name; got != "New Shared" {
		t.Fatalf("shared-model name = %q, want New Shared", got)
	}
	if _, ok := or.Models["added-model"]; !ok {
		t.Fatal("added-model missing")
	}
	if !strings.Contains(stdout.String(), "kept=1") || !strings.Contains(stdout.String(), "added=1") || !strings.Contains(stdout.String(), "updated=1") {
		t.Fatalf("unexpected stdout summary:\n%s", stdout.String())
	}
}

func TestProjectionFiltersUnsupportedModesAndNonCanonicalFields(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	upstream := `{
  "openai": {
    "id": "openai",
    "name": "OpenAI",
    "api": "https://api.openai.com/v1",
    "npm": "@ai-sdk/openai",
    "env": ["OPENAI_API_KEY"],
    "doc": "https://platform.openai.com/docs",
    "models": {
      "gpt-5-nano": {
        "id": "gpt-5-nano",
        "name": "GPT-5 Nano",
        "reasoning_options": [{"type": "effort", "values": ["low"]}],
        "interleaved": {"field": "reasoning_content"},
        "canonical_model_id": "openai/gpt-5-nano",
        "modalities": {
          "input": ["text", "text", " "],
          "output": ["text"],
          "extra": ["ignored"]
        },
        "limit": {
          "context": 128000,
          "output": 16384,
          "extra": 999
        },
        "cost": {
          "input": 0.123456789,
          "output": 0.987654321,
          "tiers": [
            {
              "tier": {"type": "output", "size": 1000},
              "input": 9.9
            },
            {
              "tier": {"type": "context", "size": 32000},
              "input": 0.25,
              "output": 1.5
            }
          ]
        },
        "experimental": {
          "modes": {
            "standard": {"cost": {"input": 0.05, "output": 0.5}},
            "Invalid Mode!": {"cost": {"input": 1.0, "output": 5.0}},
            "fast": {"cost": {"input": 0.3, "output": 2.0}}
          }
        }
      },
      "gpt-invalid-mode-only": {
        "id": "gpt-invalid-mode-only",
        "name": "GPT Invalid Mode Only",
        "experimental": {
          "modes": {
            "standard": {"cost": {"input": 0.05, "output": 0.5}}
          }
        }
      }
    }
  }
}`
	source := filepath.Join(dir, "upstream.json")
	if err := os.WriteFile(source, []byte(upstream), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"-provider", "openai", "-source", source, "-target", target}, &stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v", err)
	}

	updated, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := catalog.Parse(bytes.NewReader(updated))
	if err != nil {
		t.Fatalf("catalog.Parse() error = %v\n%s", err, updated)
	}

	nano := snapshot.Providers["openai"].Models["gpt-5-nano"]
	if nano.Cost == nil || nano.Cost.Prices.Input.NanoUSDPerMillion != 123456789 {
		t.Fatalf("unexpected input price: %+v", nano.Cost)
	}
	if len(nano.Cost.ContextTiers) != 1 || nano.Cost.ContextTiers[0].InputThresholdTokens != 32000 {
		t.Fatalf("unexpected tiers: %+v", nano.Cost.ContextTiers)
	}
	if len(nano.Cost.ModePrices) != 1 {
		t.Fatalf("unexpected mode prices: %+v", nano.Cost.ModePrices)
	}
	if _, ok := nano.Cost.ModePrices["fast"]; !ok {
		t.Fatal("expected fast mode price to remain")
	}

	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(updated, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, stripped := range []string{"reasoning_options", "interleaved", "canonical_model_id", `"standard"`, `"Invalid Mode!"`, `"env"`, `"doc"`} {
		if bytes.Contains(updated, []byte(stripped)) {
			t.Fatalf("output retained non-canonical token %s:\n%s", stripped, updated)
		}
	}
	if invalidOnly := snapshot.Providers["openai"].Models["gpt-invalid-mode-only"]; invalidOnly.Cost != nil {
		t.Fatalf("expected nil cost for invalid-mode-only model, got %+v", invalidOnly.Cost)
	}
}

func TestChannelAliasAndAllChannelsSkipsMissing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	upstream := `{
  "google": {
    "id": "google",
    "name": "Google",
    "models": {
      "gemini-2.5-pro": {
        "id": "gemini-2.5-pro",
        "name": "Gemini 2.5 Pro",
        "cost": {"input": 1.25, "output": 10}
      }
    }
  },
  "volcengine": {
    "id": "volcengine",
    "name": "Volcengine Ark",
    "models": {
      "doubao-1": {
        "id": "doubao-1",
        "name": "Doubao 1"
      }
    }
  }
}`
	source := filepath.Join(dir, "upstream.json")
	if err := os.WriteFile(source, []byte(upstream), 0o644); err != nil {
		t.Fatal(err)
	}

	// Alias resolution: -provider gemini -> google
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-provider", "gemini", "-source", source, "-target", target}, &stdout, &stderr); err != nil {
		t.Fatalf("alias run() error = %v", err)
	}
	updated, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := catalog.Parse(bytes.NewReader(updated))
	if err != nil {
		t.Fatalf("catalog.Parse() error = %v", err)
	}
	if _, ok := snapshot.Providers["google"]; !ok {
		t.Fatal("expected google provider via gemini channel alias")
	}

	// -all-channels skips missing providers (e.g. jev) with warning on stderr
	stdout.Reset()
	stderr.Reset()
	if err := run([]string{"-all-channels", "-source", source, "-target", target}, &stdout, &stderr); err != nil {
		t.Fatalf("-all-channels error = %v", err)
	}
	if !strings.Contains(stderr.String(), `skip provider "jev"`) {
		t.Fatalf("expected skip warning for jev, stderr=%s", stderr.String())
	}

	// Explicit missing provider must fail
	stdout.Reset()
	stderr.Reset()
	err = run([]string{"-provider", "missing_one", "-source", source, "-target", target}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "missing_one") {
		t.Fatalf("expected error for explicit missing provider, got %v", err)
	}
}

func TestDryRunDoesNotModifyTarget(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	initial := "{\n  \"jev\": {\n    \"id\": \"jev\",\n    \"name\": \"TypeSafe Jev\",\n    \"models\": {}\n  }\n}\n"
	if err := os.WriteFile(target, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	upstream := `{"volcengine":{"id":"volcengine","name":"Volcengine Ark","models":{"m1":{"id":"m1","name":"M1"}}}}`
	source := filepath.Join(dir, "upstream.json")
	if err := os.WriteFile(source, []byte(upstream), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"-provider", "volcengine", "-source", source, "-target", target, "-dry-run"}, &stdout, &stderr); err != nil {
		t.Fatalf("dry-run error = %v", err)
	}
	after, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != initial {
		t.Fatalf("dry-run modified target file:\ngot:\n%s\nwant:\n%s", after, initial)
	}
	if !strings.Contains(stdout.String(), "(dry-run)") {
		t.Fatalf("expected dry-run marker in stdout: %s", stdout.String())
	}
}

func TestValidationFailureLeavesTargetUntouched(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	initial := "{\n  \"jev\": {\n    \"id\": \"jev\",\n    \"name\": \"TypeSafe Jev\",\n    \"models\": {}\n  }\n}\n"
	if err := os.WriteFile(target, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	// Negative price violates catalog.Parse
	upstream := `{"volcengine":{"id":"volcengine","name":"Volcengine Ark","models":{"m1":{"id":"m1","name":"M1","cost":{"input":-1}}}}}`
	source := filepath.Join(dir, "upstream.json")
	if err := os.WriteFile(source, []byte(upstream), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := run([]string{"-provider", "volcengine", "-source", source, "-target", target}, &stdout, &stderr); err == nil {
		t.Fatal("expected validation failure for negative price")
	}
	after, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != initial {
		t.Fatalf("validation failure modified target file")
	}
}

func TestResolveSourceURLIncludeAllTypes(t *testing.T) {
	t.Parallel()

	got, err := resolveSourceLocation("https://models.dev/api.json", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://models.dev/api.json?type=all" {
		t.Fatalf("got %q", got)
	}

	got, err = resolveSourceLocation("https://models.dev/api.json?type=decision", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://models.dev/api.json?type=decision" {
		t.Fatalf("should preserve existing type param, got %q", got)
	}

	got, err = resolveSourceLocation("/tmp/local.json", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/local.json" {
		t.Fatalf("local path modified: %q", got)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("type") != "all" {
			t.Errorf("query type = %q, want all", r.URL.Query().Get("type"))
		}
		_, _ = w.Write([]byte(`{"volcengine":{"id":"volcengine","name":"Volcengine Ark","models":{"m1":{"id":"m1","name":"M1"}}}}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "official.json")
	var stdout, stderr bytes.Buffer
	if err := run([]string{"-provider", "volcengine", "-source", srv.URL + "/api.json", "-include-all-types", "-target", target, "-dry-run"}, &stdout, &stderr); err != nil {
		t.Fatalf("http run() error = %v", err)
	}
}
