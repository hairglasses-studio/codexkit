package perfaudit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAudit_DefaultsToActiveScopeAndDetectsBottlenecks(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, map[string]any{
		"version": 1,
		"repos": []map[string]any{
			{
				"name":            "active-repo",
				"category":        "app",
				"scope":           "active_first_party",
				"language":        "go",
				"baseline_target": true,
				"go_work_member":  true,
				"lifecycle":       "active",
			},
			{
				"name":            "archived-repo",
				"category":        "archive",
				"scope":           "compatibility_only",
				"language":        "go",
				"baseline_target": false,
				"go_work_member":  false,
				"lifecycle":       "archived",
			},
		},
	})
	writeFile(t, root, ".mcp.json", `{"mcpServers":{"root":{"command":"bash"}}}`)

	repoPath := filepath.Join(root, "active-repo")
	writeFile(t, repoPath, ".codex/config.toml", strings.Join([]string{
		`approval_policy = "on-request"`,
		`sandbox_mode = "workspace-write"`,
		``,
		`[mcp_servers.demo]`,
		`command = "bash"`,
		`args = ["-lc", "exec ./scripts/run-demo.sh"]`,
		``,
		`# filler to push the config above the bloat threshold`,
		strings.Repeat("# filler line\n", 130),
	}, "\n"))
	writeFile(t, repoPath, ".mcp.json", `{"mcpServers":{"demo":{"command":"bash"}}}`)
	writeFile(t, repoPath, "scripts/run-demo.sh", "#!/usr/bin/env bash\nset -euo pipefail\nexec go run ./cmd/demo-mcp\n")
	writeFile(t, repoPath, ".agents/skills/huge_skill/SKILL.md", strings.Repeat("A", 17000))
	writeFile(t, repoPath, "prompts/huge-prompt.md", strings.Repeat("B", 17000))

	archivedPath := filepath.Join(root, "archived-repo")
	writeFile(t, archivedPath, ".codex/config.toml", `approval_policy = "on-request"`+"\n")

	report := Audit(root, Options{})
	if report.Summary.Scope != "active" {
		t.Fatalf("expected active scope summary, got %q", report.Summary.Scope)
	}
	if got := len(report.Repos); got != 1 {
		t.Fatalf("expected 1 active repo in report, got %d", got)
	}

	repo := report.Repos[0]
	if repo.RepoName != "active-repo" {
		t.Fatalf("expected active-repo, got %q", repo.RepoName)
	}
	if len(repo.GoRunCodexServers) != 0 {
		t.Fatalf("expected no inline go-run codex server after script extraction, got %#v", repo.GoRunCodexServers)
	}
	if len(repo.GoRunLauncherScripts) != 1 {
		t.Fatalf("expected go-run launcher detection, got %#v", repo.GoRunLauncherScripts)
	}
	if len(repo.MissingEnabledTools) != 1 {
		t.Fatalf("expected missing enabled_tools detection, got %#v", repo.MissingEnabledTools)
	}
	if len(repo.OversizedSkills) != 1 {
		t.Fatalf("expected oversized skill detection, got %#v", repo.OversizedSkills)
	}
	if len(repo.OversizedRuntimePrompts) != 1 {
		t.Fatalf("expected oversized prompt detection, got %#v", repo.OversizedRuntimePrompts)
	}
	if report.Root.RootMCPServerCount != 1 {
		t.Fatalf("expected root MCP count 1, got %d", report.Root.RootMCPServerCount)
	}
	if report.Summary.ReposWithGoRunLaunchers != 1 {
		t.Fatalf("expected summary to count go-run repos, got %d", report.Summary.ReposWithGoRunLaunchers)
	}
	if report.Summary.ReposMissingEnabledTools != 1 {
		t.Fatalf("expected summary to count enabled-tool gaps, got %d", report.Summary.ReposMissingEnabledTools)
	}
	if report.Summary.ReposWithoutPerfHarness != 1 {
		t.Fatalf("expected summary to count missing perf harness, got %d", report.Summary.ReposWithoutPerfHarness)
	}
}

func TestAudit_AllScopesIncludesNonActiveReposAndDocsArchivePrompts(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, map[string]any{
		"version": 1,
		"repos": []map[string]any{
			{
				"name":            "docs",
				"category":        "hub",
				"scope":           "active_first_party",
				"language":        "go",
				"baseline_target": true,
				"go_work_member":  true,
				"lifecycle":       "active",
			},
			{
				"name":            "compat-repo",
				"category":        "archive",
				"scope":           "compatibility_only",
				"language":        "shell",
				"baseline_target": false,
				"go_work_member":  false,
				"lifecycle":       "archived",
			},
		},
	})
	writeFile(t, filepath.Join(root, "docs"), ".codex/config.toml", `approval_policy = "on-request"`+"\n")
	writeFile(t, filepath.Join(root, "docs"), "prompts/library.md", strings.Repeat("P", 4000))
	writeFile(t, filepath.Join(root, "compat-repo"), ".codex/config.toml", `approval_policy = "on-request"`+"\n")

	report := Audit(root, Options{AllScopes: true})
	if len(report.Repos) != 2 {
		t.Fatalf("expected all scopes to include both repos, got %d", len(report.Repos))
	}
	if report.Summary.Scope != "all" {
		t.Fatalf("expected all scope label, got %q", report.Summary.Scope)
	}
	if report.Summary.DocsArchivePromptCount != 1 {
		t.Fatalf("expected docs archive prompt count 1, got %d", report.Summary.DocsArchivePromptCount)
	}
}

func TestAudit_SkipsRuntimeArchiveAndDependencyTrees(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, map[string]any{
		"version": 1,
		"repos": []map[string]any{
			{
				"name":            "ralphglasses",
				"category":        "hub",
				"scope":           "active_operator",
				"language":        "go",
				"baseline_target": true,
				"go_work_member":  true,
				"lifecycle":       "active",
			},
		},
	})

	repoPath := filepath.Join(root, "ralphglasses")
	writeFile(t, repoPath, ".agents/skills/live/SKILL.md", "# Live\n")
	for _, rel := range []string{
		"vault/.agents/skills/secret/SKILL.md",
		"imported/legacy/.agents/skills/archive/SKILL.md",
		"vendor/example/.agents/skills/dependency/SKILL.md",
		"data/runtime/.agents/skills/generated/SKILL.md",
		".codex-worktrees/run/.agents/skills/copy/SKILL.md",
		".claude/worktrees/wt1/.agents/skills/copy/SKILL.md",
		".ouro/.agents/skills/copy/SKILL.md",
		"restricted-area/.agents/skills/copy/SKILL.md",
		"sub-wt-1/.agents/skills/copy/SKILL.md",
		".wt-1/.agents/skills/copy/SKILL.md",
		".hg-anchor-edit-1/.agents/skills/copy/SKILL.md",
	} {
		writeFile(t, repoPath, rel, strings.Repeat("X", 17000))
	}

	report := Audit(root, Options{AllScopes: true})
	if len(report.Repos) != 1 {
		t.Fatalf("expected one repo, got %d", len(report.Repos))
	}
	if got := report.Repos[0].SkillCount; got != 1 {
		t.Fatalf("SkillCount = %d, want only the live skill", got)
	}
	if got := len(report.Repos[0].OversizedSkills); got != 0 {
		t.Fatalf("runtime/archive trees leaked into audit: %#v", report.Repos[0].OversizedSkills)
	}
}

func TestAudit_SourcegraphRemoteWithoutEnabledToolsIsAllowed(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, map[string]any{
		"version": 1,
		"repos": []map[string]any{
			{
				"name":            "ralphglasses",
				"category":        "hub",
				"scope":           "active_operator",
				"language":        "go",
				"baseline_target": true,
				"go_work_member":  true,
				"lifecycle":       "active",
			},
		},
	})

	writeFile(t, filepath.Join(root, "ralphglasses"), ".codex/config.toml", strings.Join([]string{
		`approval_policy = "on-request"`,
		`sandbox_mode = "workspace-write"`,
		``,
		`[mcp_servers.sourcegraph_research]`,
		`command = "npx"`,
		`args = ["-y", "mcp-remote", "https://sourcegraph.com/.api/mcp"]`,
		``,
		`[mcp_servers.demo]`,
		`command = "bash"`,
		`args = ["-lc", "exec ./scripts/run-demo.sh"]`,
	}, "\n"))
	writeFile(t, filepath.Join(root, "ralphglasses"), "scripts/run-demo.sh", "#!/usr/bin/env bash\nset -euo pipefail\nexit 0\n")

	report := Audit(root, Options{})
	if len(report.Repos) != 1 {
		t.Fatalf("expected one repo, got %d", len(report.Repos))
	}
	repo := report.Repos[0]
	if len(repo.MissingEnabledTools) != 1 || repo.MissingEnabledTools[0] != "demo" {
		t.Fatalf("expected only non-sourcegraph server to require enabled_tools, got %#v", repo.MissingEnabledTools)
	}
}

func TestMarkdownIncludesPriorityTable(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, map[string]any{
		"version": 1,
		"repos": []map[string]any{
			{
				"name":            "active-repo",
				"category":        "app",
				"scope":           "active_first_party",
				"language":        "go",
				"baseline_target": true,
				"go_work_member":  true,
				"lifecycle":       "active",
			},
		},
	})
	writeFile(t, filepath.Join(root, "active-repo"), ".codex/config.toml", `approval_policy = "on-request"`+"\n")

	markdown := Audit(root, Options{}).Markdown()
	if !strings.Contains(markdown, "Codex Performance Audit") {
		t.Fatal("expected markdown title")
	}
	if !strings.Contains(markdown, "`active-repo`") {
		t.Fatal("expected repo name in markdown output")
	}
}

func TestAudit_IncludesActiveScopeRepos(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceManifest(t, root, map[string]any{
		"version": 1,
		"repos": []map[string]any{
			{
				"name":            "active-svc",
				"category":        "standalone-mcp",
				"scope":           "active",
				"language":        "Go",
				"baseline_target": false,
				"go_work_member":  false,
				"lifecycle":       "active",
			},
		},
	})
	writeFile(t, filepath.Join(root, "active-svc"), ".codex/config.toml", `approval_policy = "on-request"`+"\n")

	report := Audit(root, Options{})
	if len(report.Repos) != 1 || report.Repos[0].RepoName != "active-svc" {
		t.Fatalf("expected active-svc with scope=active, got %+v", report.Repos)
	}
}

func writeWorkspaceManifest(t *testing.T, root string, manifest map[string]any) {
	t.Helper()
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "workspace/manifest.json", string(data))
}

func writeFile(t *testing.T, base, name, content string) {
	t.Helper()
	path := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
