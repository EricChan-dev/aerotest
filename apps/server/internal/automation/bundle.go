package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
	"gopkg.in/yaml.v3"
)

const (
	// MaxProjectBundleBytes caps imported YAML/JSON project bundles at 16 MiB to prevent memory exhaustion.
	MaxProjectBundleBytes = 16 << 20
	ProjectBundleVersion  = "aerotest.project.v1"
)

var (
	ErrInvalidProjectBundle  = errors.New("automation: invalid project bundle")
	ErrProjectBundleTooLarge = errors.New("automation: project bundle exceeds 16 MiB size limit")
)

// ExportProjectBundle exports a full workspace-scoped Project (including Variables, PopupWatchers,
// SavedElements, TestCases, and TestSuites with redacted WebhookTokens) as YAML or indented JSON.
func ExportProjectBundle(
	ctx context.Context,
	st store.Store,
	workspaceID, projectID, format string,
) ([]byte, string, error) {
	if st == nil {
		return nil, "", errors.New("automation: store must not be nil")
	}
	workspaceID = normalizeRunnerWorkspace(workspaceID)
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil, "", fmt.Errorf("%w: projectId is required", ErrInvalidProjectBundle)
	}

	proj, err := st.GetProject(ctx, workspaceID, projectID)
	if err != nil {
		return nil, "", err
	}

	elements, err := st.ListElements(ctx, workspaceID, proj.ID)
	if err != nil {
		return nil, "", err
	}
	if elements == nil {
		elements = []protocol.SavedElement{}
	}

	cases, err := st.ListTestCases(ctx, workspaceID, proj.ID)
	if err != nil {
		return nil, "", err
	}
	if cases == nil {
		cases = []protocol.TestCase{}
	}

	suites, err := st.ListTestSuites(ctx, workspaceID, proj.ID)
	if err != nil {
		return nil, "", err
	}
	if suites == nil {
		suites = []protocol.TestSuite{}
	}
	for i := range suites {
		// Never leak live CI webhook tokens in portable exported bundles.
		suites[i].WebhookToken = ""
	}

	bundle := protocol.ProjectBundle{
		Version:    ProjectBundleVersion,
		ExportedAt: time.Now().UnixMilli(),
		Project:    proj,
		Elements:   elements,
		Cases:      cases,
		Suites:     suites,
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "yaml", "yml":
		raw, mErr := marshalJSONFaithfulYAML(bundle)
		if mErr != nil {
			return nil, "", fmt.Errorf("automation: marshal YAML bundle: %w", mErr)
		}
		return raw, "application/yaml; charset=utf-8", nil

	case "json":
		raw, mErr := json.MarshalIndent(bundle, "", "  ")
		if mErr != nil {
			return nil, "", fmt.Errorf("automation: marshal JSON bundle: %w", mErr)
		}
		raw = append(raw, '\n')
		return raw, "application/json; charset=utf-8", nil

	default:
		return nil, "", fmt.Errorf("%w: unsupported export format %q (expected yaml or json)", ErrInvalidProjectBundle, format)
	}
}

// ImportProjectBundle parses a YAML or JSON ProjectBundle, generates fresh workspace-scoped IDs for
// the Project, SavedElements, TestCases, and TestSuites, remaps all internal references
// (ElementID, includeCase RefCaseID, Suite SetupCaseID/CaseIDs/TeardownCaseID), issues fresh WebhookTokens,
// and persists the standalone project into st.
func ImportProjectBundle(
	ctx context.Context,
	st store.Store,
	workspaceID string,
	rawBytes []byte,
	format string,
	overrideProjectName string,
) (protocol.ProjectBundle, error) {
	if st == nil {
		return protocol.ProjectBundle{}, errors.New("automation: store must not be nil")
	}
	if len(rawBytes) > MaxProjectBundleBytes {
		return protocol.ProjectBundle{}, ErrProjectBundleTooLarge
	}

	workspaceID = normalizeRunnerWorkspace(workspaceID)
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(rawBytes, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: bundle payload must not be empty", ErrInvalidProjectBundle)
	}

	bundle, err := decodeProjectBundleBytes(trimmed, format)
	if err != nil {
		return protocol.ProjectBundle{}, err
	}

	proj := bundle.Project
	if override := strings.TrimSpace(overrideProjectName); override != "" {
		proj.Name = override
	} else {
		proj.Name = strings.TrimSpace(proj.Name)
	}
	if proj.Name == "" {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: project.name is required", ErrInvalidProjectBundle)
	}

	now := time.Now().UnixMilli()
	newProjID, err := randomAutoID("proj_", 8)
	if err != nil {
		return protocol.ProjectBundle{}, err
	}
	proj.ID = newProjID
	proj.WorkspaceID = workspaceID
	proj.CreatedAt = now
	proj.UpdatedAt = now
	for i := range proj.PopupWatchers {
		if strings.TrimSpace(proj.PopupWatchers[i].ID) == "" {
			pwID, _ := randomAutoID("pw_", 6)
			proj.PopupWatchers[i].ID = pwID
		}
	}

	// 1. Generate fresh Element IDs and build old -> new ElementID map.
	elIDMap := make(map[string]string, len(bundle.Elements))
	newElements := make([]protocol.SavedElement, 0, len(bundle.Elements))
	for _, el := range bundle.Elements {
		el.Name = strings.TrimSpace(el.Name)
		if el.Name == "" {
			return protocol.ProjectBundle{}, fmt.Errorf("%w: element name must not be empty", ErrInvalidProjectBundle)
		}
		oldID := strings.TrimSpace(el.ID)
		freshID, idErr := randomAutoID("el_", 8)
		if idErr != nil {
			return protocol.ProjectBundle{}, idErr
		}
		if oldID != "" {
			elIDMap[oldID] = freshID
		}
		el.ID = freshID
		el.WorkspaceID = workspaceID
		el.ProjectID = newProjID
		if strings.TrimSpace(el.Platform) == "" {
			el.Platform = protocol.PlatformAndroid
		}
		if el.Strategy == "" {
			el.Strategy = protocol.LocatorSemantic
		}
		if el.Semantic.ResourceIDTail == "" && el.Semantic.ResourceID != "" {
			el.Semantic.ResourceIDTail = protocol.ExtractResourceIDTail(el.Semantic.ResourceID)
		}
		el.CreatedAt = now
		el.UpdatedAt = now
		newElements = append(newElements, el)
	}

	// 2. First pass over Cases: generate fresh TestCase IDs and build old -> new CaseID map.
	caseIDMap := make(map[string]string, len(bundle.Cases))
	newCases := make([]protocol.TestCase, 0, len(bundle.Cases))
	for _, tc := range bundle.Cases {
		tc.Name = strings.TrimSpace(tc.Name)
		if tc.Name == "" {
			return protocol.ProjectBundle{}, fmt.Errorf("%w: test case name must not be empty", ErrInvalidProjectBundle)
		}
		oldID := strings.TrimSpace(tc.ID)
		freshID, idErr := randomAutoID("tc_", 8)
		if idErr != nil {
			return protocol.ProjectBundle{}, idErr
		}
		if oldID != "" {
			caseIDMap[oldID] = freshID
		}
		tc.ID = freshID
		tc.WorkspaceID = workspaceID
		tc.ProjectID = newProjID
		if strings.TrimSpace(tc.Platform) == "" {
			tc.Platform = protocol.PlatformAndroid
		}
		if tc.Steps == nil {
			tc.Steps = []protocol.TestStep{}
		}
		tc.CreatedAt = now
		tc.UpdatedAt = now
		newCases = append(newCases, tc)
	}

	// 3. Second pass over Cases: remap TestStep.ElementID and TestStep.RefCaseID.
	for i := range newCases {
		steps := make([]protocol.TestStep, len(newCases[i].Steps))
		copy(steps, newCases[i].Steps)
		for j := range steps {
			if steps[j].Order <= 0 {
				steps[j].Order = j + 1
			}
			if strings.TrimSpace(steps[j].ID) == "" {
				steps[j].ID = fmt.Sprintf("step_%d", j+1)
			}
			if oldEl := strings.TrimSpace(steps[j].ElementID); oldEl != "" {
				if mapped, ok := elIDMap[oldEl]; ok {
					steps[j].ElementID = mapped
				}
			}
			if oldRef := strings.TrimSpace(steps[j].RefCaseID); oldRef != "" {
				if mapped, ok := caseIDMap[oldRef]; ok {
					steps[j].RefCaseID = mapped
				}
			} else if steps[j].Type == protocol.StepIncludeCase && strings.TrimSpace(steps[j].Selector) != "" {
				if mapped, ok := caseIDMap[strings.TrimSpace(steps[j].Selector)]; ok {
					steps[j].RefCaseID = mapped
					steps[j].Selector = ""
				}
			}
			if steps[j].Target != nil {
				t := *steps[j].Target
				if t.ResourceIDTail == "" && t.ResourceID != "" {
					t.ResourceIDTail = protocol.ExtractResourceIDTail(t.ResourceID)
				}
				steps[j].Target = &t
			}
		}
		newCases[i].Steps = steps
	}

	// 4. Remap TestSuites (SetupCaseID, CaseIDs, TeardownCaseID) and generate fresh WebhookTokens.
	newSuites := make([]protocol.TestSuite, 0, len(bundle.Suites))
	for _, suite := range bundle.Suites {
		suite.Name = strings.TrimSpace(suite.Name)
		if suite.Name == "" {
			return protocol.ProjectBundle{}, fmt.Errorf("%w: test suite name must not be empty", ErrInvalidProjectBundle)
		}
		freshSuiteID, idErr := randomAutoID("suite_", 8)
		if idErr != nil {
			return protocol.ProjectBundle{}, idErr
		}
		freshToken, tokErr := GenerateWebhookToken()
		if tokErr != nil {
			return protocol.ProjectBundle{}, tokErr
		}

		suite.ID = freshSuiteID
		suite.WorkspaceID = workspaceID
		suite.ProjectID = newProjID
		suite.WebhookToken = freshToken
		suite.CreatedAt = now
		suite.UpdatedAt = now

		if oldSetup := strings.TrimSpace(suite.SetupCaseID); oldSetup != "" {
			if mapped, ok := caseIDMap[oldSetup]; ok {
				suite.SetupCaseID = mapped
			}
		}
		if oldTd := strings.TrimSpace(suite.TeardownCaseID); oldTd != "" {
			if mapped, ok := caseIDMap[oldTd]; ok {
				suite.TeardownCaseID = mapped
			}
		}
		mappedCases := make([]string, 0, len(suite.CaseIDs))
		for _, rawCID := range suite.CaseIDs {
			cid := strings.TrimSpace(rawCID)
			if cid == "" {
				continue
			}
			if mapped, ok := caseIDMap[cid]; ok {
				mappedCases = append(mappedCases, mapped)
			} else {
				mappedCases = append(mappedCases, cid)
			}
		}
		suite.CaseIDs = mappedCases
		newSuites = append(newSuites, suite)
	}

	// 5. Persist imported project graph.
	if err := st.CreateProject(ctx, proj); err != nil {
		return protocol.ProjectBundle{}, err
	}
	for _, el := range newElements {
		if err := st.UpsertElement(ctx, el); err != nil {
			return protocol.ProjectBundle{}, err
		}
	}
	for _, tc := range newCases {
		if err := st.CreateOrUpdateTestCase(ctx, tc); err != nil {
			return protocol.ProjectBundle{}, err
		}
	}
	for _, suite := range newSuites {
		if err := st.CreateOrUpdateTestSuite(ctx, suite); err != nil {
			return protocol.ProjectBundle{}, err
		}
	}

	return protocol.ProjectBundle{
		Version:    firstNonEmpty(bundle.Version, ProjectBundleVersion),
		ExportedAt: now,
		Project:    proj,
		Elements:   newElements,
		Cases:      newCases,
		Suites:     newSuites,
	}, nil
}

func decodeProjectBundleBytes(trimmed []byte, format string) (protocol.ProjectBundle, error) {
	fmtLower := strings.ToLower(strings.TrimSpace(format))
	switch fmtLower {
	case "json":
		var b protocol.ProjectBundle
		if err := json.Unmarshal(trimmed, &b); err != nil {
			return protocol.ProjectBundle{}, fmt.Errorf("%w: invalid JSON: %v", ErrInvalidProjectBundle, err)
		}
		return b, nil
	case "yaml", "yml":
		return unmarshalYAMLProjectBundle(trimmed)
	case "":
		if trimmed[0] == '{' {
			var b protocol.ProjectBundle
			if err := json.Unmarshal(trimmed, &b); err == nil {
				return b, nil
			}
		}
		return unmarshalYAMLProjectBundle(trimmed)
	default:
		return protocol.ProjectBundle{}, fmt.Errorf("%w: unsupported import format %q", ErrInvalidProjectBundle, format)
	}
}

func unmarshalYAMLProjectBundle(raw []byte) (protocol.ProjectBundle, error) {
	var generic any
	if err := yaml.Unmarshal(raw, &generic); err != nil {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: invalid YAML: %v", ErrInvalidProjectBundle, err)
	}
	normalized, err := normalizeYAMLValueForJSON(generic)
	if err != nil {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: %v", ErrInvalidProjectBundle, err)
	}
	objMap, ok := normalized.(map[string]any)
	if !ok {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: root document must be a mapping/object", ErrInvalidProjectBundle)
	}
	jsonBytes, err := json.Marshal(objMap)
	if err != nil {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: %v", ErrInvalidProjectBundle, err)
	}
	var bundle protocol.ProjectBundle
	if err := json.Unmarshal(jsonBytes, &bundle); err != nil {
		return protocol.ProjectBundle{}, fmt.Errorf("%w: %v", ErrInvalidProjectBundle, err)
	}
	return bundle, nil
}

func normalizeYAMLValueForJSON(v any) (any, error) {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			norm, err := normalizeYAMLValueForJSON(elem)
			if err != nil {
				return nil, err
			}
			out[k] = norm
		}
		return out, nil
	case map[any]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			norm, err := normalizeYAMLValueForJSON(elem)
			if err != nil {
				return nil, err
			}
			out[fmt.Sprint(k)] = norm
		}
		return out, nil
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			norm, err := normalizeYAMLValueForJSON(elem)
			if err != nil {
				return nil, err
			}
			out[i] = norm
		}
		return out, nil
	default:
		return val, nil
	}
}

// marshalJSONFaithfulYAML serializes v into YAML while preserving exact JSON struct field names
// (camelCase tags) and exact struct declaration field ordering.
func marshalJSONFaithfulYAML(v any) ([]byte, error) {
	jsonBytes, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(jsonBytes))
	dec.UseNumber()
	node, err := decodeJSONTokenToYAMLNode(dec)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		_ = enc.Close()
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeJSONTokenToYAMLNode(dec *json.Decoder) (*yaml.Node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	return convertJSONTokenToYAMLNode(dec, tok)
}

func convertJSONTokenToYAMLNode(dec *json.Decoder, tok json.Token) (*yaml.Node, error) {
	switch v := tok.(type) {
	case json.Delim:
		switch v {
		case '{':
			n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				keyStr, ok := keyTok.(string)
				if !ok {
					return nil, fmt.Errorf("expected JSON object key string, got %T", keyTok)
				}
				valNode, err := decodeJSONTokenToYAMLNode(dec)
				if err != nil {
					return nil, err
				}
				n.Content = append(n.Content,
					&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: keyStr},
					valNode,
				)
			}
			if _, err := dec.Token(); err != nil { // consume '}'
				return nil, err
			}
			return n, nil

		case '[':
			n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			for dec.More() {
				elemNode, err := decodeJSONTokenToYAMLNode(dec)
				if err != nil {
					return nil, err
				}
				n.Content = append(n.Content, elemNode)
			}
			if _, err := dec.Token(); err != nil { // consume ']'
				return nil, err
			}
			return n, nil

		default:
			return nil, fmt.Errorf("unexpected JSON delimiter %v", v)
		}

	case string:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}, nil
	case bool:
		if v {
			return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "true"}, nil
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"}, nil
	case json.Number:
		rawNum := v.String()
		tag := "!!int"
		if strings.ContainsAny(rawNum, ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: rawNum}, nil
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
	default:
		if errors.Is(io.EOF, nil) {
			return nil, io.EOF
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Value: fmt.Sprint(v)}, nil
	}
}
