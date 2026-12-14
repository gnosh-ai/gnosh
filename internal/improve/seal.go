package improve

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// What keeps the machine's sessions on the machine.
//
// The proposing model is the machine's own, and so are its side requests
// and its fallback: the run names it for all three (Agent.SideModel), so a
// config that sends side requests or a fallback to a hosted model sends
// none of this run's. Its lane of the model server is laid over the config
// for the run alone.
//
// The audit is a hosted model, and it is shown the pull request and
// gnosh's public code and nothing else: its gnosh runs in a home, a config
// folder and a data folder made for it alone, with the audits' own key and
// one provider, in safe mode, so that no session, memory, instruction,
// setting, hook, skill or server of the machine's reaches it; its work tree
// lies in the system's temporary folder, whose path says nothing of the
// person; and its tools only read that work tree.

// slotSettings is what --settings lays over the config for the proposing
// model's run: its requests and its side requests on improveSlot, as a
// second chat's lane is set (a provider's extraBody and sideExtraBody are
// replaced whole). "" with no lane set.
func slotSettings(s Settings) string {
	p := provider(s.Propose)
	if s.Slot < 0 || p == "" {
		return ""
	}
	slot := map[string]int{"id_slot": s.Slot}
	raw, err := json.Marshal(map[string]any{"providers": map[string]any{p: map[string]any{"extraBody": slot, "sideExtraBody": slot}}})
	if err != nil {
		return ""
	}
	return string(raw)
}

// sealedConfig is the whole config of an audit's gnosh: one provider, whose
// key comes from the environment, and the one model, registered with what
// the Anthropic models that may audit share (a window of a million tokens,
// replies of up to 128,000, and the effort dial from low to max): gnosh
// gives a model it does not know only thinking on or off, which would
// leave the audit at the model's own default effort.
func sealedConfig(model string) ([]byte, error) {
	id := "anthropic/" + modelID(model)
	raw, err := json.MarshalIndent(map[string]any{
		"providers": map[string]any{"anthropic": map[string]any{
			"type": "anthropic", "apiKey": "${ANTHROPIC_API_KEY}", "listModels": false,
		}},
		"models": map[string]any{id: map[string]any{
			"contextWindow": 1_000_000, "maxOutputTokens": 128_000,
			"thinkingLevels": []string{"low", "medium", "high", "xhigh", "max"},
		}},
		"model": id,
		// Neither the user nor the machine is named to the audit.
		"options": map[string]any{"includeMachineNames": false},
	}, "", "  ")
	return append(raw, '\n'), err
}

// sealedAudit makes the environment of an audit's gnosh: a home, a config
// folder and a data folder of its own, which hold nothing of the
// machine's, and the audits' key from keyFile. done takes them away.
func sealedAudit(keyFile, model string) (env []string, done func(), err error) {
	raw, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, nil, fmt.Errorf("the audits' key: %v", err)
	}
	key := strings.TrimSpace(string(raw))
	if key == "" {
		return nil, nil, fmt.Errorf("the audits' key file %s is empty", keyFile)
	}
	dir, err := os.MkdirTemp("", "gnosh-audit-")
	if err != nil {
		return nil, nil, err
	}
	done = func() { _ = os.RemoveAll(dir) }
	home := filepath.Join(dir, "home")
	cfg := filepath.Join(dir, "config")
	data := filepath.Join(dir, "data")
	for _, d := range []string{home, cfg, data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			done()
			return nil, nil, err
		}
	}
	conf, err := sealedConfig(model)
	if err == nil {
		err = os.WriteFile(filepath.Join(cfg, "gnosh.json"), conf, 0o600)
	}
	if err != nil {
		done()
		return nil, nil, err
	}
	env = []string{
		"HOME=" + home,
		"GNOSH_CONFIG_DIR=" + cfg,
		"GNOSH_DATA_DIR=" + data,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"PATH=" + os.Getenv("PATH"),
		"TMPDIR=" + os.TempDir(),
		"ANTHROPIC_API_KEY=" + key,
	}
	if lang := os.Getenv("LANG"); lang != "" {
		env = append(env, "LANG="+lang)
	}
	return env, done, nil
}

// auditWork is the folder the audits' work trees are made in: the system's
// temporary folder, whose path says nothing of the person.
func auditWork() string { return filepath.Join(os.TempDir(), "gnosh-improve-audit") }
