package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"runtime/debug"
	"sort"
	"strings"
)

// ServerContract advertises the server's wire schema, shared JSON catalog
// fingerprints, and compiled VCS revision so browser clients can detect
// mismatched servers or stale local binaries without manual version bumps.
type ServerContract struct {
	ProtocolVersion int               `json:"protocolVersion"`
	VCSRevision     string            `json:"vcsRevision,omitempty"`
	VCSModified     bool              `json:"vcsModified,omitempty"`
	CharacterFields []string          `json:"characterFields"`
	WelcomeFields   []string          `json:"welcomeFields"`
	ContractHashes  map[string]string `json:"contractHashes"`
}

// JSONFieldNames returns the sorted JSON property names emitted for a struct
// type, including promoted fields from anonymous embedded structs.
func JSONFieldNames(t reflect.Type) []string {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	seen := make(map[string]struct{})
	var collect func(reflect.Type)
	collect = func(st reflect.Type) {
		for i := 0; i < st.NumField(); i++ {
			field := st.Field(i)
			if !field.IsExported() {
				continue
			}
			tag := field.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := tag
			if idx := strings.IndexByte(tag, ','); idx >= 0 {
				name = tag[:idx]
			}
			if name == "" && field.Anonymous {
				ft := field.Type
				for ft.Kind() == reflect.Ptr {
					ft = ft.Elem()
				}
				if ft.Kind() == reflect.Struct {
					collect(ft)
					continue
				}
			}
			if name == "" {
				name = field.Name
			}
			seen[name] = struct{}{}
		}
	}
	collect(t)
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// buildRevisionOverride and buildModifiedOverride can be injected via -ldflags
// when building inside containers whose build context excludes .git.
var (
	buildRevisionOverride string
	buildModifiedOverride string
)

// BuildVCSInfo reads the VCS revision and dirty bit automatically stamped into
// Go binaries by `go build`.
func BuildVCSInfo() (revision string, modified bool) {
	info, ok := debug.ReadBuildInfo()
	if ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
	}
	if revision == "" && buildRevisionOverride != "" {
		revision = buildRevisionOverride
		if buildModifiedOverride == "true" {
			modified = true
		}
	}
	return revision, modified
}

func stripJSONKeys(value any, strip map[string]struct{}) any {
	switch typed := value.(type) {
	case map[string]any:
		cleaned := make(map[string]any, len(typed))
		for k, v := range typed {
			if _, drop := strip[k]; drop {
				continue
			}
			cleaned[k] = stripJSONKeys(v, strip)
		}
		return cleaned
	case []any:
		cleaned := make([]any, len(typed))
		for i, entry := range typed {
			cleaned[i] = stripJSONKeys(entry, strip)
		}
		return cleaned
	default:
		return value
	}
}

// CanonicalJSONHash hashes a JSON document deterministically (sorted keys,
// compact encoding, no HTML escaping) after optionally stripping metadata keys.
func CanonicalJSONHash(raw []byte, stripKeys ...string) (string, error) {
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return "", fmt.Errorf("parse contract JSON: %w", err)
	}
	if len(stripKeys) > 0 {
		strip := make(map[string]struct{}, len(stripKeys))
		for _, key := range stripKeys {
			strip[key] = struct{}{}
		}
		decoded = stripJSONKeys(decoded, strip)
	}
	return CanonicalValueHash(decoded)
}

// CanonicalValueHash hashes an already-normalized Go value as compact sorted JSON.
func CanonicalValueHash(value any) (string, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", fmt.Errorf("encode canonical contract JSON: %w", err)
	}
	canonical := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:8]), nil
}
