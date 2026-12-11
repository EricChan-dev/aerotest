package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	DefaultMaxCompactElements = 60
	minVisibleElementArea     = 16
)

// CompactElement is a token-efficient semantic representation of a visible UI element
// with a stable short reference (#E1..#En) for LLM and heuristic planning.
type CompactElement struct {
	Ref         string            `json:"ref"`
	Text        string            `json:"text,omitempty"`
	ContentDesc string            `json:"contentDesc,omitempty"`
	ResourceID  string            `json:"resourceId,omitempty"`
	ClassName   string            `json:"className,omitempty"`
	Clickable   bool              `json:"clickable"`
	Editable    bool              `json:"editable"`
	Scrollable  bool              `json:"scrollable"`
	Bounds      protocol.UIBounds `json:"bounds"`
	CenterX     int               `json:"centerX"`
	CenterY     int               `json:"centerY"`
}

// CompressUIHierarchy traverses root depth-first, pruning empty layout wrappers and tiny
// invisible nodes (area <= 16), keeping up to maxElements (default 60) meaningful elements
// tagged #E1..#En, and returns a deterministic SHA-256 short fingerprint for loop detection.
func CompressUIHierarchy(root *protocol.UINode, maxElements int) ([]CompactElement, string) {
	if maxElements <= 0 {
		maxElements = DefaultMaxCompactElements
	}
	out := make([]CompactElement, 0, min(maxElements, 32))
	if root != nil {
		var walk func(node *protocol.UINode)
		walk = func(node *protocol.UINode) {
			if node == nil || len(out) >= maxElements {
				return
			}
			width := node.Bounds.Right - node.Bounds.Left
			height := node.Bounds.Bottom - node.Bounds.Top
			area := 0
			if width > 0 && height > 0 {
				area = width * height
			}

			text := strings.TrimSpace(node.Text)
			desc := strings.TrimSpace(node.ContentDesc)
			resID := strings.TrimSpace(node.ResourceID)
			className := strings.TrimSpace(node.ClassName)
			editable := isEditableClassName(className)

			hasSignal := text != "" || desc != "" || resID != "" || node.Clickable || node.Scrollable || editable
			if area > minVisibleElementArea && hasSignal {
				ref := fmt.Sprintf("#E%d", len(out)+1)
				out = append(out, CompactElement{
					Ref:         ref,
					Text:        truncatePromptField(text, 120),
					ContentDesc: truncatePromptField(desc, 120),
					ResourceID:  truncatePromptField(resID, 120),
					ClassName:   shortClassName(className),
					Clickable:   node.Clickable,
					Editable:    editable,
					Scrollable:  node.Scrollable,
					Bounds:      node.Bounds,
					CenterX:     (node.Bounds.Left + node.Bounds.Right) / 2,
					CenterY:     (node.Bounds.Top + node.Bounds.Bottom) / 2,
				})
				if len(out) >= maxElements {
					return
				}
			}

			for i := range node.Children {
				if len(out) >= maxElements {
					return
				}
				walk(&node.Children[i])
			}
		}
		walk(root)
	}
	return out, computeElementsFingerprint(out)
}

// FormatCompactElementsPrompt formats compressed elements into a compact, readable table
// suitable for LLM system/user prompts.
func FormatCompactElementsPrompt(elements []CompactElement) string {
	if len(elements) == 0 {
		return "(no visible interactive UI elements)"
	}
	var sb strings.Builder
	for i, el := range elements {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(el.Ref)
		flags := make([]string, 0, 3)
		if el.Clickable {
			flags = append(flags, "click")
		}
		if el.Editable {
			flags = append(flags, "edit")
		}
		if el.Scrollable {
			flags = append(flags, "scroll")
		}
		if len(flags) > 0 {
			sb.WriteString(" [")
			sb.WriteString(strings.Join(flags, ","))
			sb.WriteByte(']')
		}
		if el.ClassName != "" {
			sb.WriteByte(' ')
			sb.WriteString(el.ClassName)
		}
		if el.Text != "" {
			sb.WriteString(fmt.Sprintf(" text=%q", el.Text))
		}
		if el.ContentDesc != "" && el.ContentDesc != el.Text {
			sb.WriteString(fmt.Sprintf(" desc=%q", el.ContentDesc))
		}
		if el.ResourceID != "" {
			tail := protocol.ExtractResourceIDTail(el.ResourceID)
			if tail == "" {
				tail = el.ResourceID
			}
			sb.WriteString(fmt.Sprintf(" id=%q", tail))
		}
		sb.WriteString(fmt.Sprintf(" @(%d,%d)", el.CenterX, el.CenterY))
	}
	return sb.String()
}

func isEditableClassName(className string) bool {
	if className == "" {
		return false
	}
	lower := strings.ToLower(className)
	return strings.Contains(lower, "edittext") ||
		strings.Contains(lower, "textfield") ||
		strings.Contains(lower, "textinput") ||
		strings.Contains(lower, "searchview") ||
		strings.Contains(lower, "securetextfield") ||
		strings.HasSuffix(lower, "input")
}

func shortClassName(className string) string {
	if idx := strings.LastIndexByte(className, '.'); idx >= 0 && idx+1 < len(className) {
		return className[idx+1:]
	}
	return className
}

func truncatePromptField(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func computeElementsFingerprint(elements []CompactElement) string {
	h := sha256.New()
	for _, el := range elements {
		_, _ = fmt.Fprintf(h, "%s|%s|%s|%s|%s|%t|%t|%t|%d,%d,%d,%d\n",
			el.Ref, el.Text, el.ContentDesc, el.ResourceID, el.ClassName,
			el.Clickable, el.Editable, el.Scrollable,
			el.Bounds.Left, el.Bounds.Top, el.Bounds.Right, el.Bounds.Bottom,
		)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// FindElementByRef looks up a CompactElement by its "#En" reference (case-insensitive).
func FindElementByRef(elements []CompactElement, ref string) *CompactElement {
	want := strings.ToUpper(strings.TrimSpace(ref))
	if want == "" {
		return nil
	}
	if !strings.HasPrefix(want, "#") && strings.HasPrefix(want, "E") {
		want = "#" + want
	}
	for i := range elements {
		if strings.ToUpper(elements[i].Ref) == want {
			return &elements[i]
		}
	}
	return nil
}
