package automation

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/EricChan-dev/aerotest/packages/protocol"
)

const (
	// MinSemanticMatchScore prevents blind mis-clicks on Follower devices when an expected UI element is absent.
	MinSemanticMatchScore = 65.0
	maxPromotedParentArea = 0.35
)

var ErrElementNotFound = errors.New("automation: target element not found")

// LocatorHealer is the open extension hook for Phase 3 AI Visual/Semantic Self-Healing.
// When standard locating times out in Runner and a LocatorHealer is registered, Runner invokes HealLocator.
type LocatorHealer interface {
	HealLocator(
		ctx context.Context,
		step protocol.TestStep,
		tree protocol.UIHierarchyResult,
		screenshotBase64 string,
	) (*protocol.UINode, string, error)
}

// LocateStepNode locates the target UINode for a TestStep, including substring text assertions for StepAssertTextContains.
func LocateStepNode(tree protocol.UIHierarchyResult, step protocol.TestStep) (*protocol.UINode, string, error) {
	if step.Type == protocol.StepAssertTextContains {
		wantText := step.Text
		if wantText == "" {
			wantText = step.Selector
		}
		if wantText == "" {
			return nil, "", errors.New("automation: assertTextContains requires non-empty text or selector")
		}
		if (step.Strategy == "" || step.Strategy == protocol.LocatorText) &&
			(step.Selector == "" || step.Selector == wantText) &&
			step.Target == nil {
			if n := findFirstDFS(&tree.Root, func(cand *protocol.UINode) bool {
				return cand.ClassName != "hierarchy" &&
					(strings.Contains(cand.Text, wantText) || strings.Contains(cand.ContentDesc, wantText))
			}); n != nil {
				cp := *n
				return &cp, "text", nil
			}
			return nil, "", fmt.Errorf("%w: no node containing text %q", ErrElementNotFound, wantText)
		}

		n, matchedBy, err := LocateNode(tree, step.Strategy, step.Selector, step.Target)
		if err != nil {
			return nil, "", err
		}
		if !subtreeContainsText(n, wantText) {
			return nil, "", fmt.Errorf("%w: located node does not contain text %q", ErrElementNotFound, wantText)
		}
		return n, matchedBy, nil
	}

	return LocateNode(tree, step.Strategy, step.Selector, step.Target)
}

// LocateNode resolves a UINode inside tree using the requested LocatorStrategy ("id" | "accessibilityId" | "text" | "xpath" | "semantic").
func LocateNode(
	tree protocol.UIHierarchyResult,
	strategy protocol.LocatorStrategy,
	selector string,
	target *protocol.SemanticTarget,
) (*protocol.UINode, string, error) {
	strat := protocol.LocatorStrategy(strings.TrimSpace(string(strategy)))
	sel := selector

	if strat == "" {
		trimmedSel := strings.TrimSpace(sel)
		switch {
		case strings.HasPrefix(trimmedSel, "/"):
			strat = protocol.LocatorXPath
			sel = trimmedSel
		case trimmedSel == "" && target != nil:
			strat = protocol.LocatorSemantic
		case strings.Contains(trimmedSel, ":id/"):
			strat = protocol.LocatorID
			sel = trimmedSel
		default:
			if trimmedSel != "" {
				if n, by, err := locateByAutoSelector(&tree.Root, trimmedSel); err == nil && n != nil {
					return n, by, nil
				}
			}
			if target != nil {
				strat = protocol.LocatorSemantic
			} else {
				return nil, "", fmt.Errorf("%w: empty locator strategy and selector %q", ErrElementNotFound, selector)
			}
		}
	}

	switch strat {
	case protocol.LocatorID:
		trimmed := strings.TrimSpace(sel)
		if trimmed == "" {
			return nil, "", fmt.Errorf("%w: empty id selector", ErrElementNotFound)
		}
		if n := findFirstDFS(&tree.Root, func(cand *protocol.UINode) bool {
			return cand.ResourceID == trimmed
		}); n != nil {
			cp := *n
			return &cp, protocol.SyncMatchedByResourceID, nil
		}
		wantTail := protocol.ExtractResourceIDTail(trimmed)
		if wantTail == "" {
			wantTail = trimmed
		}
		if n := findFirstDFS(&tree.Root, func(cand *protocol.UINode) bool {
			return extractComparableIDTail(cand.ResourceID) == wantTail
		}); n != nil {
			cp := *n
			return &cp, protocol.SyncMatchedByResourceIDTail, nil
		}
		return nil, "", fmt.Errorf("%w: resource-id %q", ErrElementNotFound, trimmed)

	case protocol.LocatorAccessibilityID:
		if sel == "" {
			return nil, "", fmt.Errorf("%w: empty accessibilityId selector", ErrElementNotFound)
		}
		if n := findFirstDFS(&tree.Root, func(cand *protocol.UINode) bool {
			return cand.ContentDesc == sel
		}); n != nil {
			cp := *n
			return &cp, protocol.SyncMatchedByContentDesc, nil
		}
		return nil, "", fmt.Errorf("%w: accessibilityId %q", ErrElementNotFound, sel)

	case protocol.LocatorText:
		if sel == "" {
			return nil, "", fmt.Errorf("%w: empty text selector", ErrElementNotFound)
		}
		if n := findFirstDFS(&tree.Root, func(cand *protocol.UINode) bool {
			return cand.Text == sel
		}); n != nil {
			cp := *n
			return &cp, protocol.SyncMatchedByText, nil
		}
		return nil, "", fmt.Errorf("%w: text %q", ErrElementNotFound, sel)

	case protocol.LocatorXPath:
		n, err := evaluateXPath(&tree.Root, strings.TrimSpace(sel))
		if err != nil {
			return nil, "", err
		}
		if n == nil {
			return nil, "", fmt.Errorf("%w: xpath %q", ErrElementNotFound, sel)
		}
		cp := *n
		return &cp, "xpath", nil

	case protocol.LocatorSemantic:
		var sem protocol.SemanticTarget
		if target != nil {
			sem = *target
		} else if strings.TrimSpace(sel) != "" {
			sem = parseFingerprintOrSelector(sel)
		}
		n, reason, score := FindBestSemanticMatchInTree(tree, sem)
		if n == nil || score < MinSemanticMatchScore {
			return nil, "", fmt.Errorf("%w: semantic target (best score %.1f < %.1f)", ErrElementNotFound, score, MinSemanticMatchScore)
		}
		cp := *n
		return &cp, reason, nil

	default:
		return nil, "", fmt.Errorf("automation: unsupported locator strategy %q", strategy)
	}
}

func locateByAutoSelector(root *protocol.UINode, sel string) (*protocol.UINode, string, error) {
	if n := findFirstDFS(root, func(cand *protocol.UINode) bool {
		return cand.ResourceID == sel
	}); n != nil {
		cp := *n
		return &cp, protocol.SyncMatchedByResourceID, nil
	}
	if n := findFirstDFS(root, func(cand *protocol.UINode) bool {
		return extractComparableIDTail(cand.ResourceID) == sel
	}); n != nil {
		cp := *n
		return &cp, protocol.SyncMatchedByResourceIDTail, nil
	}
	if n := findFirstDFS(root, func(cand *protocol.UINode) bool {
		return cand.ClassName == sel
	}); n != nil {
		cp := *n
		return &cp, "className", nil
	}
	if n := findFirstDFS(root, func(cand *protocol.UINode) bool {
		return cand.Text == sel
	}); n != nil {
		cp := *n
		return &cp, protocol.SyncMatchedByText, nil
	}
	if n := findFirstDFS(root, func(cand *protocol.UINode) bool {
		return cand.ContentDesc == sel
	}); n != nil {
		cp := *n
		return &cp, protocol.SyncMatchedByContentDesc, nil
	}
	return nil, "", ErrElementNotFound
}

func subtreeContainsText(n *protocol.UINode, sub string) bool {
	if n == nil {
		return false
	}
	if strings.Contains(n.Text, sub) || strings.Contains(n.ContentDesc, sub) {
		return true
	}
	for i := range n.Children {
		if subtreeContainsText(&n.Children[i], sub) {
			return true
		}
	}
	return false
}

func findFirstDFS(n *protocol.UINode, pred func(*protocol.UINode) bool) *protocol.UINode {
	if n == nil {
		return nil
	}
	if pred(n) {
		return n
	}
	for i := range n.Children {
		if found := findFirstDFS(&n.Children[i], pred); found != nil {
			return found
		}
	}
	return nil
}

// --- XPath Evaluator (supports //Tag[@attr=concat(...)] & /hierarchy/ClassA[1]/*[2]) ---

func evaluateXPath(root *protocol.UINode, expr string) (*protocol.UINode, error) {
	if root == nil {
		return nil, ErrElementNotFound
	}
	if expr == "" {
		return nil, fmt.Errorf("%w: empty xpath expression", ErrElementNotFound)
	}

	outerIdx := 1
	if strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, "]") {
		if lastOpen := strings.LastIndex(expr, ")["); lastOpen > 0 {
			idxStr := strings.TrimSuffix(expr[lastOpen+2:], "]")
			if k, err := strconv.Atoi(strings.TrimSpace(idxStr)); err == nil && k >= 1 {
				outerIdx = k
				expr = strings.TrimSpace(expr[1:lastOpen])
			}
		}
	}

	if strings.HasPrefix(expr, "//") {
		return evaluateDescendantXPath(root, expr[2:], outerIdx)
	}
	if strings.HasPrefix(expr, "/") {
		return evaluateHierarchicalXPath(root, expr)
	}
	return nil, fmt.Errorf("automation: unsupported xpath syntax %q", expr)
}

func evaluateDescendantXPath(root *protocol.UINode, rest string, outerIdx int) (*protocol.UINode, error) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return nil, fmt.Errorf("automation: invalid descendant xpath %q", "//"+rest)
	}

	tag := rest
	brackets := ""
	if bIdx := strings.IndexByte(rest, '['); bIdx >= 0 {
		tag = strings.TrimSpace(rest[:bIdx])
		brackets = strings.TrimSpace(rest[bIdx:])
	}
	if tag == "" {
		return nil, fmt.Errorf("automation: missing tag in xpath %q", "//"+rest)
	}

	var predFn func(*protocol.UINode) bool
	targetOccurrence := outerIdx

	for brackets != "" {
		closeIdx, err := findMatchingBracket(brackets)
		if err != nil {
			return nil, err
		}
		inner := strings.TrimSpace(brackets[1:closeIdx])
		brackets = strings.TrimSpace(brackets[closeIdx+1:])

		if idx, iErr := strconv.Atoi(inner); iErr == nil {
			if idx < 1 {
				return nil, fmt.Errorf("%w: invalid 1-based xpath index %d", ErrElementNotFound, idx)
			}
			targetOccurrence = idx
			continue
		}

		fn, pErr := parseXPathAttributePredicate(inner)
		if pErr != nil {
			return nil, pErr
		}
		prevFn := predFn
		if prevFn == nil {
			predFn = fn
		} else {
			predFn = func(n *protocol.UINode) bool {
				return prevFn(n) && fn(n)
			}
		}
	}

	matchCount := 0
	var matched *protocol.UINode
	var walk func(n *protocol.UINode)
	walk = func(n *protocol.UINode) {
		if n == nil || matched != nil {
			return
		}
		if n.ClassName != "hierarchy" && (tag == "*" || n.ClassName == tag) {
			if predFn == nil || predFn(n) {
				matchCount++
				if matchCount == targetOccurrence {
					matched = n
					return
				}
			}
		}
		for i := range n.Children {
			walk(&n.Children[i])
			if matched != nil {
				return
			}
		}
	}
	walk(root)
	if matched == nil {
		return nil, fmt.Errorf("%w: xpath //%s", ErrElementNotFound, rest)
	}
	return matched, nil
}

func evaluateHierarchicalXPath(root *protocol.UINode, expr string) (*protocol.UINode, error) {
	if expr == "/hierarchy" {
		return root, nil
	}

	trimmed := strings.TrimPrefix(expr, "/")
	segments := splitXPathPathSegments(trimmed)
	if len(segments) == 0 {
		return nil, fmt.Errorf("automation: invalid hierarchical xpath %q", expr)
	}

	startIdx := 0
	var cur *protocol.UINode
	var virtualHier protocol.UINode

	if segments[0] == "hierarchy" || segments[0] == "hierarchy[1]" {
		startIdx = 1
		if root.ClassName == "hierarchy" {
			cur = root
		} else {
			virtualHier = protocol.UINode{
				ClassName: "hierarchy",
				Enabled:   true,
				Children:  []protocol.UINode{*root},
			}
			cur = &virtualHier
		}
	} else {
		virtualHier = protocol.UINode{
			ClassName: "hierarchy",
			Enabled:   true,
			Children:  []protocol.UINode{*root},
		}
		cur = &virtualHier
	}

	for _, seg := range segments[startIdx:] {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		next, err := stepHierarchicalSegment(cur, seg)
		if err != nil {
			return nil, err
		}
		cur = next
	}
	return cur, nil
}

func stepHierarchicalSegment(parent *protocol.UINode, seg string) (*protocol.UINode, error) {
	if parent == nil {
		return nil, ErrElementNotFound
	}
	tag := seg
	brackets := ""
	if bIdx := strings.IndexByte(seg, '['); bIdx >= 0 {
		tag = strings.TrimSpace(seg[:bIdx])
		brackets = strings.TrimSpace(seg[bIdx:])
	}

	wantIndex := 1
	var predFn func(*protocol.UINode) bool

	for brackets != "" {
		closeIdx, err := findMatchingBracket(brackets)
		if err != nil {
			return nil, err
		}
		inner := strings.TrimSpace(brackets[1:closeIdx])
		brackets = strings.TrimSpace(brackets[closeIdx+1:])

		if k, iErr := strconv.Atoi(inner); iErr == nil {
			if k < 1 {
				return nil, fmt.Errorf("%w: invalid 1-based xpath index %d in %q", ErrElementNotFound, k, seg)
			}
			wantIndex = k
			continue
		}
		fn, pErr := parseXPathAttributePredicate(inner)
		if pErr != nil {
			return nil, pErr
		}
		predFn = fn
	}

	// In PopulateNodeLocators, `*[k]` uses the 1-based overall child index (`i+1`),
	// while named `ClassName[k]` uses the 1-based sibling occurrence count for that ClassName.
	if tag == "*" && predFn == nil {
		if wantIndex > len(parent.Children) {
			return nil, fmt.Errorf("%w: wildcard child *[%d] out of range (%d children)", ErrElementNotFound, wantIndex, len(parent.Children))
		}
		return &parent.Children[wantIndex-1], nil
	}

	seen := 0
	for i := range parent.Children {
		child := &parent.Children[i]
		if tag != "*" && child.ClassName != tag {
			continue
		}
		if predFn != nil && !predFn(child) {
			continue
		}
		seen++
		if seen == wantIndex {
			return child, nil
		}
	}
	return nil, fmt.Errorf("%w: segment %q", ErrElementNotFound, seg)
}

func splitXPathPathSegments(s string) []string {
	var out []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	bracketDepth := 0

	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
			cur.WriteByte(ch)
		case ch == '"' && !inSingle:
			inDouble = !inDouble
			cur.WriteByte(ch)
		case !inSingle && !inDouble && ch == '[':
			bracketDepth++
			cur.WriteByte(ch)
		case !inSingle && !inDouble && ch == ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
			cur.WriteByte(ch)
		case !inSingle && !inDouble && bracketDepth == 0 && ch == '/':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func findMatchingBracket(s string) (int, error) {
	if len(s) == 0 || s[0] != '[' {
		return -1, fmt.Errorf("automation: expected '[' in xpath predicate %q", s)
	}
	inSingle := false
	inDouble := false
	depth := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case !inSingle && !inDouble && ch == '[':
			depth++
		case !inSingle && !inDouble && ch == ']':
			depth--
			if depth == 0 {
				return i, nil
			}
		}
	}
	return -1, fmt.Errorf("automation: unclosed '[' in xpath predicate %q", s)
}

func parseXPathAttributePredicate(pred string) (func(*protocol.UINode) bool, error) {
	pred = strings.TrimSpace(pred)
	if strings.HasPrefix(pred, "contains(") && strings.HasSuffix(pred, ")") {
		inner := strings.TrimSpace(pred[len("contains(") : len(pred)-1])
		commaIdx := findTopLevelComma(inner)
		if commaIdx < 0 {
			return nil, fmt.Errorf("automation: invalid contains() predicate %q", pred)
		}
		attrName := strings.TrimPrefix(strings.TrimSpace(inner[:commaIdx]), "@")
		val, err := parseXPathValueExpr(strings.TrimSpace(inner[commaIdx+1:]))
		if err != nil {
			return nil, err
		}
		return func(n *protocol.UINode) bool {
			return strings.Contains(nodeAttrValue(n, attrName), val)
		}, nil
	}

	if !strings.HasPrefix(pred, "@") {
		return nil, fmt.Errorf("automation: unsupported xpath predicate %q", pred)
	}
	eqIdx := strings.IndexByte(pred, '=')
	if eqIdx <= 1 {
		return nil, fmt.Errorf("automation: expected @attr=value in xpath predicate %q", pred)
	}
	attrName := strings.TrimSpace(pred[1:eqIdx])
	valExpr := strings.TrimSpace(pred[eqIdx+1:])
	wantVal, err := parseXPathValueExpr(valExpr)
	if err != nil {
		return nil, err
	}
	return func(n *protocol.UINode) bool {
		return nodeAttrValue(n, attrName) == wantVal
	}, nil
}

func findTopLevelComma(s string) int {
	inSingle := false
	inDouble := false
	parenDepth := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\'' && !inDouble:
			inSingle = !inSingle
		case ch == '"' && !inSingle:
			inDouble = !inDouble
		case !inSingle && !inDouble && ch == '(':
			parenDepth++
		case !inSingle && !inDouble && ch == ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case !inSingle && !inDouble && parenDepth == 0 && ch == ',':
			return i
		}
	}
	return -1
}

// parseXPathValueExpr parses `'literal'`, `"literal"`, and `concat('Don', "'", 't')` expressions.
func parseXPathValueExpr(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	if len(expr) >= 2 && expr[0] == '\'' && expr[len(expr)-1] == '\'' && !strings.Contains(expr[1:len(expr)-1], "'") {
		return expr[1 : len(expr)-1], nil
	}
	if len(expr) >= 2 && expr[0] == '"' && expr[len(expr)-1] == '"' && !strings.Contains(expr[1:len(expr)-1], "\"") {
		return expr[1 : len(expr)-1], nil
	}
	if strings.HasPrefix(expr, "concat(") && strings.HasSuffix(expr, ")") {
		inner := expr[len("concat(") : len(expr)-1]
		var out strings.Builder
		i := 0
		n := len(inner)
		for i < n {
			for i < n && (inner[i] == ' ' || inner[i] == '\t') {
				i++
			}
			if i >= n {
				break
			}
			quote := inner[i]
			if quote != '\'' && quote != '"' {
				return "", fmt.Errorf("automation: invalid quote %q in concat(%s)", quote, inner)
			}
			i++
			start := i
			for i < n && inner[i] != quote {
				i++
			}
			if i >= n {
				return "", fmt.Errorf("automation: unterminated string literal in concat(%s)", inner)
			}
			out.WriteString(inner[start:i])
			i++ // consume closing quote
			for i < n && (inner[i] == ' ' || inner[i] == '\t') {
				i++
			}
			if i < n {
				if inner[i] != ',' {
					return "", fmt.Errorf("automation: expected ',' in concat(%s) at offset %d", inner, i)
				}
				i++
			}
		}
		return out.String(), nil
	}
	return "", fmt.Errorf("automation: unsupported xpath value expression %q", expr)
}

func nodeAttrValue(n *protocol.UINode, attr string) string {
	switch attr {
	case "resource-id", "name", "id":
		return n.ResourceID
	case "content-desc", "label":
		return n.ContentDesc
	case "text", "value":
		return n.Text
	case "class", "type":
		return n.ClassName
	case "package", "bundleId":
		return n.PackageName
	default:
		return ""
	}
}

// --- Cross-ROM / Cross-Resolution Semantic Element Matcher ---

// FindBestSemanticMatch scores every enabled non-zero-bounds UINode in root against target,
// promoting a non-clickable leaf TextView to its compact clickable parent container when appropriate.
// Returns (nil, "notFound", bestScore) whenever bestScore < 65.
func FindBestSemanticMatch(root protocol.UINode, target protocol.SemanticTarget) (*protocol.UINode, string, float64) {
	w, h := inferTreeDimensions(&root)
	return findBestSemanticMatchWithDimensions(&root, w, h, target)
}

// FindBestSemanticMatchInTree evaluates FindBestSemanticMatch using tree.Width/Height (with bounds fallback).
func FindBestSemanticMatchInTree(tree protocol.UIHierarchyResult, target protocol.SemanticTarget) (*protocol.UINode, string, float64) {
	w, h := tree.Width, tree.Height
	if w <= 0 || h <= 0 {
		iw, ih := inferTreeDimensions(&tree.Root)
		if w <= 0 {
			w = iw
		}
		if h <= 0 {
			h = ih
		}
	}
	return findBestSemanticMatchWithDimensions(&tree.Root, w, h, target)
}

func findBestSemanticMatchWithDimensions(
	root *protocol.UINode,
	screenW, screenH int,
	target protocol.SemanticTarget,
) (*protocol.UINode, string, float64) {
	if root == nil {
		return nil, protocol.SyncMatchedByNotFound, 0
	}
	target = normalizeSemanticTarget(target)

	screenArea := float64(screenW * screenH)
	var (
		bestNode            *protocol.UINode
		bestClickableParent *protocol.UINode
		bestReason          = protocol.SyncMatchedByNotFound
		bestScore           float64
	)

	var walk func(n *protocol.UINode, ancestors []*protocol.UINode)
	walk = func(n *protocol.UINode, ancestors []*protocol.UINode) {
		if n == nil {
			return
		}
		if n.Enabled && n.ClassName != "hierarchy" && hasNonZeroBounds(n.Bounds) {
			hasClickableAnc, promotableParent := findClickableAncestors(ancestors, screenArea)
			score, reason := scoreSemanticCandidate(n, target, hasClickableAnc, screenW, screenH)
			if score > bestScore {
				bestScore = score
				bestNode = n
				bestClickableParent = promotableParent
				bestReason = reason
			}
		}
		nextAnc := append(ancestors, n)
		for i := range n.Children {
			walk(&n.Children[i], nextAnc)
		}
	}
	walk(root, nil)

	if bestNode == nil || bestScore < MinSemanticMatchScore {
		return nil, protocol.SyncMatchedByNotFound, bestScore
	}

	chosen := bestNode
	// Promote non-clickable leaf TextView/ImageView inside a compact clickable parent container if needed.
	if !chosen.Clickable && len(chosen.Children) == 0 && bestClickableParent != nil && isPromotableLeafClass(chosen.ClassName) {
		chosen = bestClickableParent
	}

	cp := *chosen
	return &cp, bestReason, bestScore
}

func scoreSemanticCandidate(
	node *protocol.UINode,
	target protocol.SemanticTarget,
	hasClickableAnc bool,
	screenW, screenH int,
) (float64, string) {
	var (
		score         float64
		primaryReason string
		isInteractive = node.Clickable || hasClickableAnc
	)

	// 1. ResourceID exact (+100) or :id/<tail> suffix (+92)
	if target.ResourceID != "" && node.ResourceID == target.ResourceID {
		score += 100.0
		primaryReason = protocol.SyncMatchedByResourceID
	} else {
		wantTail := target.ResourceIDTail
		if wantTail == "" && target.ResourceID != "" {
			wantTail = extractComparableIDTail(target.ResourceID)
		}
		nodeTail := extractComparableIDTail(node.ResourceID)
		if wantTail != "" && nodeTail != "" && nodeTail == wantTail {
			score += 92.0
			primaryReason = protocol.SyncMatchedByResourceIDTail
		}
	}

	// 2. Text (+85, +10 interactive bonus), ContentDesc (+82), or case-insensitive trimmed match (+70)
	interactiveBonusApplied := false
	matchedTextExact := target.Text != "" && node.Text == target.Text
	matchedDescExact := target.ContentDesc != "" && node.ContentDesc == target.ContentDesc

	if matchedTextExact {
		score += 85.0
		if isInteractive {
			score += 10.0
			interactiveBonusApplied = true
		}
		if primaryReason == "" {
			primaryReason = protocol.SyncMatchedByText
		}
	}

	if matchedDescExact {
		score += 82.0
		if isInteractive && !interactiveBonusApplied {
			score += 10.0
			interactiveBonusApplied = true
		}
		if primaryReason == "" {
			primaryReason = protocol.SyncMatchedByContentDesc
		}
	}

	if !matchedTextExact && !matchedDescExact {
		tText := strings.TrimSpace(target.Text)
		tDesc := strings.TrimSpace(target.ContentDesc)
		nText := strings.TrimSpace(node.Text)
		nDesc := strings.TrimSpace(node.ContentDesc)

		ciTextMatch := tText != "" && ((nText != "" && strings.EqualFold(nText, tText)) || (nDesc != "" && strings.EqualFold(nDesc, tText)))
		ciDescMatch := tDesc != "" && ((nDesc != "" && strings.EqualFold(nDesc, tDesc)) || (nText != "" && strings.EqualFold(nText, tDesc)))

		if ciTextMatch || ciDescMatch {
			score += 70.0
			if isInteractive {
				score += 10.0
			}
			if primaryReason == "" {
				primaryReason = protocol.SyncMatchedBySemantic
			}
		}
	}

	// 3. Compatible widget role / class (+10)
	if compatibleWidgetRole(node.ClassName, target.ClassName, isInteractive) {
		score += 10.0
	}

	// 4. Spatial proximity tie-breaker: (1 - hypot(nodeNormX - target.NormX, nodeNormY - target.NormY)) * 8 pts
	if screenW > 0 && screenH > 0 {
		cx := float64(node.Bounds.Left+node.Bounds.Right) / 2.0
		cy := float64(node.Bounds.Top+node.Bounds.Bottom) / 2.0
		nodeNormX := clamp01(cx / float64(screenW))
		nodeNormY := clamp01(cy / float64(screenH))
		dist := math.Hypot(nodeNormX-clamp01(target.NormX), nodeNormY-clamp01(target.NormY))
		score += (1.0 - math.Min(1.0, dist)) * 8.0
	}

	if primaryReason == "" {
		primaryReason = protocol.SyncMatchedBySemantic
	}
	return score, primaryReason
}

func normalizeSemanticTarget(t protocol.SemanticTarget) protocol.SemanticTarget {
	if t.SemanticFingerprint != "" {
		parts := strings.SplitN(t.SemanticFingerprint, "|", 4)
		if len(parts) == 4 {
			if t.PackageName == "" {
				t.PackageName = parts[0]
			}
			if t.ResourceID == "" {
				t.ResourceID = parts[1]
			}
			if t.ClassName == "" {
				t.ClassName = parts[2]
			}
			if t.Text == "" && t.ContentDesc == "" {
				t.Text = parts[3]
			}
		}
	}
	if t.ResourceIDTail == "" && t.ResourceID != "" {
		t.ResourceIDTail = protocol.ExtractResourceIDTail(t.ResourceID)
	}
	return t
}

func parseFingerprintOrSelector(sel string) protocol.SemanticTarget {
	if strings.Count(sel, "|") >= 3 {
		return normalizeSemanticTarget(protocol.SemanticTarget{SemanticFingerprint: sel})
	}
	if strings.Contains(sel, ":id/") {
		return normalizeSemanticTarget(protocol.SemanticTarget{ResourceID: sel})
	}
	return protocol.SemanticTarget{Text: sel}
}

func extractComparableIDTail(resID string) string {
	resID = strings.TrimSpace(resID)
	if resID == "" {
		return ""
	}
	if tail := protocol.ExtractResourceIDTail(resID); tail != "" {
		return tail
	}
	if !strings.Contains(resID, "/") {
		return resID
	}
	return ""
}

func findClickableAncestors(ancestors []*protocol.UINode, screenArea float64) (bool, *protocol.UINode) {
	hasAny := false
	var nearestPromotable *protocol.UINode
	for i := len(ancestors) - 1; i >= 0; i-- {
		anc := ancestors[i]
		if !anc.Enabled || !anc.Clickable || !hasNonZeroBounds(anc.Bounds) {
			continue
		}
		hasAny = true
		if nearestPromotable == nil {
			area := float64((anc.Bounds.Right - anc.Bounds.Left) * (anc.Bounds.Bottom - anc.Bounds.Top))
			if screenArea <= 0 || (area/screenArea) <= maxPromotedParentArea {
				nearestPromotable = anc
			}
		}
	}
	return hasAny, nearestPromotable
}

func isPromotableLeafClass(cls string) bool {
	role := classifyWidgetRole(cls)
	return role == "text" || role == "image" || role == "button" || cls == ""
}

func compatibleWidgetRole(nodeClass, targetClass string, nodeInteractive bool) bool {
	nodeClass = strings.TrimSpace(nodeClass)
	targetClass = strings.TrimSpace(targetClass)
	if nodeClass == "" || targetClass == "" {
		return false
	}
	if strings.EqualFold(nodeClass, targetClass) {
		return true
	}
	nr := classifyWidgetRole(nodeClass)
	tr := classifyWidgetRole(targetClass)
	if nr != "" && nr == tr {
		return true
	}
	// Across custom ROMs & Compose/UIKit, buttons are frequently rendered as interactive TextViews/ImageViews.
	if nodeInteractive && ((tr == "button" && (nr == "text" || nr == "image")) || (nr == "button" && (tr == "text" || tr == "image"))) {
		return true
	}
	return false
}

func classifyWidgetRole(cls string) string {
	lower := strings.ToLower(cls)
	switch {
	case strings.Contains(lower, "edittext") || strings.Contains(lower, "textfield") || strings.Contains(lower, "searchfield"):
		return "input"
	case strings.Contains(lower, "checkbox") || strings.Contains(lower, "switch") || strings.Contains(lower, "radiobutton") || strings.Contains(lower, "toggle"):
		return "toggle"
	case strings.Contains(lower, "button"):
		return "button"
	case strings.Contains(lower, "textview") || strings.Contains(lower, "statictext"):
		return "text"
	case strings.Contains(lower, "imageview") || strings.HasSuffix(lower, "image") || strings.HasSuffix(lower, "icon"):
		return "image"
	default:
		return ""
	}
}

func hasNonZeroBounds(b protocol.UIBounds) bool {
	return b.Right > b.Left && b.Bottom > b.Top
}

func inferTreeDimensions(n *protocol.UINode) (int, int) {
	if n == nil {
		return 0, 0
	}
	maxR := n.Bounds.Right
	maxB := n.Bounds.Bottom
	for i := range n.Children {
		cr, cb := inferTreeDimensions(&n.Children[i])
		if cr > maxR {
			maxR = cr
		}
		if cb > maxB {
			maxB = cb
		}
	}
	return maxR, maxB
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
