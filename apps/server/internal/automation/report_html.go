package automation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/store"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

type htmlMatrixColumn struct {
	Key   string
	Title string
	Role  string
}

type htmlMatrixCell struct {
	HasRun      bool
	RunAnchorID string
	Status      string
	StatusClass string
	DurationStr string
	HealedSteps int
}

type htmlMatrixRow struct {
	DeviceSerial string
	DeviceModel  string
	Cells        []htmlMatrixCell
}

type htmlStepView struct {
	Order           int
	Name            string
	Type            string
	Status          string
	StatusClass     string
	MatchedBy       string
	ExtractedVar    string
	ExtractedValue  string
	DismissedPopups []string
	HealingReason   string
	Error           string
	DurationMs      int64
	HasScreenshot   bool
	ScreenshotURI   template.URL
}

type htmlRunCardView struct {
	AnchorID     string
	RunID        string
	CaseID       string
	CaseName     string
	DeviceSerial string
	DeviceModel  string
	Status       string
	StatusClass  string
	TotalSteps   int
	PassedSteps  int
	FailedSteps  int
	HealedSteps  int
	DurationStr  string
	StartedStr   string
	AISummary    string
	Steps        []htmlStepView
}

type htmlSuiteReportData struct {
	SuiteRunID    string
	SuiteID       string
	SuiteName     string
	ProjectID     string
	WorkspaceID   string
	TriggerSource string
	Status        string
	StatusClass   string
	PassRatePct   string
	TotalRuns     int
	PassedRuns    int
	FailedRuns    int
	HealedSteps   int
	DeviceCount   int
	StartedStr    string
	FinishedStr   string
	DurationStr   string
	Columns       []htmlMatrixColumn
	Rows          []htmlMatrixRow
	Runs          []htmlRunCardView
}

var suiteReportTemplate = template.Must(template.New("suite_report").Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>AeroTest 测试套件报告 — {{.SuiteName}} ({{.SuiteRunID}})</title>
  <style>
    :root {
      --bg: #f8fafc;
      --surface: #ffffff;
      --border: #e2e8f0;
      --text: #0f172a;
      --muted: #64748b;
      --pass-bg: #dcfce7;
      --pass-fg: #166534;
      --fail-bg: #fee2e2;
      --fail-fg: #991b1b;
      --heal-bg: #fef3c7;
      --heal-fg: #92400e;
      --skip-bg: #f1f5f9;
      --skip-fg: #475569;
      --run-bg: #dbeafe;
      --run-fg: #1e40af;
      --accent: #2563eb;
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 24px;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "PingFang SC", "Microsoft YaHei", sans-serif;
      background: var(--bg);
      color: var(--text);
      line-height: 1.5;
    }
    .container { max-width: 1240px; margin: 0 auto; }
    .card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 20px 24px;
      margin-bottom: 20px;
      box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
    }
    .header-top {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
    }
    h1 { margin: 0; font-size: 22px; font-weight: 700; }
    h2 { margin: 0 0 14px 0; font-size: 16px; font-weight: 600; }
    .meta-row {
      margin-top: 10px;
      display: flex;
      flex-wrap: wrap;
      gap: 16px;
      font-size: 13px;
      color: var(--muted);
    }
    .badge {
      display: inline-flex;
      align-items: center;
      gap: 4px;
      padding: 2px 10px;
      border-radius: 999px;
      font-size: 12px;
      font-weight: 600;
      text-decoration: none;
    }
    .status-pass { background: var(--pass-bg); color: var(--pass-fg); }
    .status-fail { background: var(--fail-bg); color: var(--fail-fg); }
    .status-heal { background: var(--heal-bg); color: var(--heal-fg); }
    .status-skip { background: var(--skip-bg); color: var(--skip-fg); }
    .status-run  { background: var(--run-bg);  color: var(--run-fg); }
    .metrics {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
      gap: 12px;
      margin-top: 18px;
    }
    .metric-box {
      border: 1px solid var(--border);
      border-radius: 10px;
      padding: 12px 14px;
      background: #fcfdff;
    }
    .metric-label { font-size: 12px; color: var(--muted); }
    .metric-val { font-size: 22px; font-weight: 700; margin-top: 4px; }
    .table-wrap { overflow-x: auto; }
    table {
      width: 100%;
      border-collapse: collapse;
      font-size: 13px;
    }
    th, td {
      border-bottom: 1px solid var(--border);
      padding: 10px 12px;
      text-align: left;
      vertical-align: top;
    }
    th {
      background: #f8fafc;
      font-weight: 600;
      color: #334155;
      white-space: nowrap;
    }
    .mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; }
    .muted { color: var(--muted); }
    .pill {
      display: inline-block;
      margin: 2px 4px 2px 0;
      padding: 1px 8px;
      border-radius: 6px;
      font-size: 11px;
      background: #eff6ff;
      color: #1d4ed8;
      border: 1px solid #bfdbfe;
    }
    .pill-popup {
      background: #fdf4ff;
      color: #86198f;
      border-color: #f5d0fe;
    }
    .pill-heal {
      background: #fffbeb;
      color: #b45309;
      border-color: #fde68a;
    }
    .err-box {
      margin-top: 6px;
      padding: 8px 10px;
      border-radius: 6px;
      background: #fef2f2;
      border: 1px solid #fecaca;
      color: #991b1b;
      font-size: 12px;
      white-space: pre-wrap;
      word-break: break-word;
    }
    .ai-box {
      margin: 12px 0;
      padding: 10px 14px;
      border-radius: 8px;
      background: #eef2ff;
      border: 1px solid #c7d2fe;
      color: #312e81;
      font-size: 13px;
      white-space: pre-wrap;
    }
    details.shot { margin-top: 6px; }
    details.shot summary {
      cursor: pointer;
      color: var(--accent);
      font-size: 12px;
      font-weight: 500;
    }
    details.shot img {
      margin-top: 8px;
      max-width: 280px;
      max-height: 520px;
      border-radius: 8px;
      border: 1px solid var(--border);
      display: block;
    }
    @media print {
      body { background: #ffffff; padding: 0; }
      .card { box-shadow: none; break-inside: avoid; }
      details.shot[open] img { max-height: 360px; }
    }
  </style>
</head>
<body>
  <div class="container">
    <section class="card">
      <div class="header-top">
        <div>
          <h1>{{.SuiteName}}</h1>
          <div class="meta-row">
            <span>套件运行 ID: <strong class="mono">{{.SuiteRunID}}</strong></span>
            <span>项目: <strong class="mono">{{.ProjectID}}</strong></span>
            <span>触发来源: <strong>{{.TriggerSource}}</strong></span>
            <span>开始时间: <strong>{{.StartedStr}}</strong></span>
            <span>总耗时: <strong>{{.DurationStr}}</strong></span>
          </div>
        </div>
        <span class="badge {{.StatusClass}}">{{.Status}}</span>
      </div>
      <div class="metrics">
        <div class="metric-box">
          <div class="metric-label">综合通过率</div>
          <div class="metric-val">{{.PassRatePct}}</div>
        </div>
        <div class="metric-box">
          <div class="metric-label">覆盖真机数</div>
          <div class="metric-val">{{.DeviceCount}}</div>
        </div>
        <div class="metric-box">
          <div class="metric-label">子任务总数 (通过 / 失败)</div>
          <div class="metric-val">{{.TotalRuns}} ({{.PassedRuns}} / {{.FailedRuns}})</div>
        </div>
        <div class="metric-box">
          <div class="metric-label">AI 自愈步骤数</div>
          <div class="metric-val">{{.HealedSteps}}</div>
        </div>
      </div>
    </section>

    <section class="card">
      <h2>多机型 × 用例执行矩阵 (Device × Case Matrix)</h2>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>设备机型 / 序列号</th>
              {{- range .Columns}}
              <th>{{.Title}}</th>
              {{- end}}
            </tr>
          </thead>
          <tbody>
            {{- range .Rows}}
            <tr>
              <td>
                <div><strong>{{.DeviceModel}}</strong></div>
                <div class="mono muted">{{.DeviceSerial}}</div>
              </td>
              {{- range .Cells}}
              <td>
                {{- if .HasRun}}
                <a class="badge {{.StatusClass}}" href="#{{.RunAnchorID}}">{{.Status}}</a>
                <div class="muted" style="font-size:11px;margin-top:4px;">
                  {{.DurationStr}}{{if gt .HealedSteps 0}} · 自愈 {{.HealedSteps}}{{end}}
                </div>
                {{- else}}
                <span class="badge status-skip">未执行</span>
                {{- end}}
              </td>
              {{- end}}
            </tr>
            {{- end}}
          </tbody>
        </table>
      </div>
    </section>

    {{- range .Runs}}
    <section class="card" id="{{.AnchorID}}">
      <div class="header-top">
        <div>
          <h2 style="margin-bottom:4px;">{{.CaseName}} — {{.DeviceModel}} <span class="mono muted">({{.DeviceSerial}})</span></h2>
          <div class="meta-row" style="margin-top:4px;">
            <span>Run ID: <span class="mono">{{.RunID}}</span></span>
            <span>步骤: {{.PassedSteps}} 通过 / {{.HealedSteps}} 自愈 / {{.FailedSteps}} 失败 (共 {{.TotalSteps}} 步)</span>
            <span>耗时: {{.DurationStr}}</span>
          </div>
        </div>
        <span class="badge {{.StatusClass}}">{{.Status}}</span>
      </div>
      {{- if .AISummary}}
      <div class="ai-box"><strong>AI 诊断摘要：</strong>{{.AISummary}}</div>
      {{- end}}
      <div class="table-wrap" style="margin-top:12px;">
        <table>
          <thead>
            <tr>
              <th style="width:52px;">#</th>
              <th>步骤名称</th>
              <th style="width:130px;">动作类型</th>
              <th style="width:96px;">状态</th>
              <th>定位与运行元数据</th>
              <th style="width:90px;">耗时</th>
            </tr>
          </thead>
          <tbody>
            {{- range .Steps}}
            <tr>
              <td class="mono">{{.Order}}</td>
              <td><strong>{{.Name}}</strong></td>
              <td class="mono">{{.Type}}</td>
              <td><span class="badge {{.StatusClass}}">{{.Status}}</span></td>
              <td>
                {{- if .MatchedBy}}<span class="pill">定位: {{.MatchedBy}}</span>{{end}}
                {{- if .ExtractedVar}}<span class="pill mono">{{.ExtractedVar}} = {{.ExtractedValue}}</span>{{end}}
                {{- range .DismissedPopups}}<span class="pill pill-popup">消弹窗: {{.}}</span>{{end}}
                {{- if .HealingReason}}<div style="margin-top:4px;"><span class="pill pill-heal">AI 自愈: {{.HealingReason}}</span></div>{{end}}
                {{- if .Error}}<div class="err-box">{{.Error}}</div>{{end}}
                {{- if .HasScreenshot}}
                <details class="shot">
                  <summary>查看现场截图</summary>
                  <img src="{{.ScreenshotURI}}" alt="Step {{.Order}} Screenshot" loading="lazy" />
                </details>
                {{- end}}
              </td>
              <td class="mono">{{.DurationMs}} ms</td>
            </tr>
            {{- end}}
          </tbody>
        </table>
      </div>
    </section>
    {{- end}}
  </div>
</body>
</html>
`))

// RenderSuiteRunHTML renders a standalone, offline-ready, XSS-safe HTML matrix report
// for a workspace-scoped TestSuiteRun and all of its constituent per-device TestRuns.
func RenderSuiteRunHTML(
	ctx context.Context,
	st store.Store,
	workspaceID, suiteRunID string,
) ([]byte, error) {
	if st == nil {
		return nil, errors.New("automation: store must not be nil")
	}
	workspaceID = normalizeRunnerWorkspace(workspaceID)
	suiteRunID = strings.TrimSpace(suiteRunID)
	if suiteRunID == "" {
		return nil, store.ErrNotFound
	}

	sr, err := st.GetTestSuiteRun(ctx, workspaceID, suiteRunID)
	if err != nil {
		return nil, err
	}

	runs := make([]protocol.TestRun, 0, len(sr.RunIDs))
	for _, rid := range sr.RunIDs {
		if run, rErr := st.GetTestRun(ctx, workspaceID, rid); rErr == nil {
			runs = append(runs, run)
		}
	}

	// Build ordered columns (distinct CaseName/CaseID execution slots) and Device rows.
	colIndexByKey := make(map[string]int)
	columns := make([]htmlMatrixColumn, 0)
	addCol := func(key, title string) int {
		if idx, exists := colIndexByKey[key]; exists {
			return idx
		}
		idx := len(columns)
		colIndexByKey[key] = idx
		columns = append(columns, htmlMatrixColumn{
			Key:   key,
			Title: title,
		})
		return idx
	}

	// Pre-seed columns from TestSuite definition if still available so skipped cases also appear in matrix.
	if suite, sErr := st.GetTestSuite(ctx, workspaceID, sr.SuiteID); sErr == nil {
		if sid := strings.TrimSpace(suite.SetupCaseID); sid != "" {
			title := "[Setup] " + sid
			if tc, err := st.GetTestCase(ctx, workspaceID, sid); err == nil {
				title = "[Setup] " + tc.Name
			}
			addCol("setup:"+sid, title)
		}
		for i, cid := range suite.CaseIDs {
			cid = strings.TrimSpace(cid)
			if cid == "" {
				continue
			}
			title := cid
			if tc, err := st.GetTestCase(ctx, workspaceID, cid); err == nil {
				title = tc.Name
			}
			addCol(fmt.Sprintf("case:%d:%s", i, cid), title)
		}
		if tid := strings.TrimSpace(suite.TeardownCaseID); tid != "" {
			title := "[Teardown] " + tid
			if tc, err := st.GetTestCase(ctx, workspaceID, tid); err == nil {
				title = "[Teardown] " + tc.Name
			}
			addCol("teardown:"+tid, title)
		}
	}

	deviceOrder := make([]string, 0, len(sr.DeviceSerials))
	deviceModels := make(map[string]string, len(sr.DeviceSerials))
	seenDevice := make(map[string]bool, len(sr.DeviceSerials))
	for _, ser := range sr.DeviceSerials {
		ser = strings.TrimSpace(ser)
		if ser != "" && !seenDevice[ser] {
			seenDevice[ser] = true
			deviceOrder = append(deviceOrder, ser)
			deviceModels[ser] = ser
		}
	}
	for _, run := range runs {
		if !seenDevice[run.DeviceSerial] {
			seenDevice[run.DeviceSerial] = true
			deviceOrder = append(deviceOrder, run.DeviceSerial)
		}
		if strings.TrimSpace(run.DeviceModel) != "" {
			deviceModels[run.DeviceSerial] = run.DeviceModel
		}
	}

	// Map (deviceSerial, colIdx) -> cell while also ensuring runs not matching pre-seeded columns get a column.
	perDeviceBusinessCounter := make(map[string]map[string]int)
	cellGrid := make(map[string]map[int]htmlMatrixCell)

	runCards := make([]htmlRunCardView, 0, len(runs))
	for i, run := range runs {
		anchorID := fmt.Sprintf("run-%d", i+1)
		colKey := resolveMatrixColumnKey(run, columns, perDeviceBusinessCounter)
		colIdx := addCol(colKey, firstNonEmpty(run.CaseName, run.CaseID))

		if cellGrid[run.DeviceSerial] == nil {
			cellGrid[run.DeviceSerial] = make(map[int]htmlMatrixCell)
		}
		cellGrid[run.DeviceSerial][colIdx] = htmlMatrixCell{
			HasRun:      true,
			RunAnchorID: anchorID,
			Status:      run.Status,
			StatusClass: cssClassForStatus(run.Status),
			DurationStr: formatDurationMillis(run.StartedAt, run.FinishedAt),
			HealedSteps: run.HealedSteps,
		}

		stepViews := make([]htmlStepView, 0, len(run.Steps))
		for _, stp := range run.Steps {
			shotURI, hasShot := buildSafeDataImageURL(stp.ScreenshotBase64)
			stepViews = append(stepViews, htmlStepView{
				Order:           stp.Order,
				Name:            stp.Name,
				Type:            string(stp.Type),
				Status:          stp.Status,
				StatusClass:     cssClassForStatus(stp.Status),
				MatchedBy:       stp.MatchedBy,
				ExtractedVar:    stp.ExtractedVar,
				ExtractedValue:  stp.ExtractedValue,
				DismissedPopups: stp.DismissedPopups,
				HealingReason:   stp.HealingReason,
				Error:           stp.Error,
				DurationMs:      stp.DurationMs,
				HasScreenshot:   hasShot,
				ScreenshotURI:   shotURI,
			})
		}

		runCards = append(runCards, htmlRunCardView{
			AnchorID:     anchorID,
			RunID:        run.ID,
			CaseID:       run.CaseID,
			CaseName:     firstNonEmpty(run.CaseName, run.CaseID),
			DeviceSerial: run.DeviceSerial,
			DeviceModel:  firstNonEmpty(run.DeviceModel, run.DeviceSerial),
			Status:       run.Status,
			StatusClass:  cssClassForStatus(run.Status),
			TotalSteps:   run.TotalSteps,
			PassedSteps:  run.PassedSteps,
			FailedSteps:  run.FailedSteps,
			HealedSteps:  run.HealedSteps,
			DurationStr:  formatDurationMillis(run.StartedAt, run.FinishedAt),
			StartedStr:   formatUnixMillisUTC8(run.StartedAt),
			AISummary:    run.AISummary,
			Steps:        stepViews,
		})
	}

	rows := make([]htmlMatrixRow, 0, len(deviceOrder))
	for _, ser := range deviceOrder {
		cells := make([]htmlMatrixCell, len(columns))
		for cIdx := range columns {
			if c, ok := cellGrid[ser][cIdx]; ok {
				cells[cIdx] = c
			}
		}
		rows = append(rows, htmlMatrixRow{
			DeviceSerial: ser,
			DeviceModel:  firstNonEmpty(deviceModels[ser], ser),
			Cells:        cells,
		})
	}

	passRate := "0.0%"
	if sr.TotalRuns > 0 {
		passRate = fmt.Sprintf("%.1f%%", float64(sr.PassedRuns)*100.0/float64(sr.TotalRuns))
	}

	data := htmlSuiteReportData{
		SuiteRunID:    sr.ID,
		SuiteID:       sr.SuiteID,
		SuiteName:     firstNonEmpty(sr.SuiteName, sr.SuiteID),
		ProjectID:     sr.ProjectID,
		WorkspaceID:   sr.WorkspaceID,
		TriggerSource: firstNonEmpty(sr.TriggerSource, "manual"),
		Status:        sr.Status,
		StatusClass:   cssClassForStatus(sr.Status),
		PassRatePct:   passRate,
		TotalRuns:     sr.TotalRuns,
		PassedRuns:    sr.PassedRuns,
		FailedRuns:    sr.FailedRuns,
		HealedSteps:   sr.HealedSteps,
		DeviceCount:   len(deviceOrder),
		StartedStr:    formatUnixMillisUTC8(sr.StartedAt),
		FinishedStr:   formatUnixMillisUTC8(sr.FinishedAt),
		DurationStr:   formatDurationMillis(sr.StartedAt, sr.FinishedAt),
		Columns:       columns,
		Rows:          rows,
		Runs:          runCards,
	}

	var buf bytes.Buffer
	if err := suiteReportTemplate.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("automation: render suite HTML report: %w", err)
	}
	return buf.Bytes(), nil
}

func resolveMatrixColumnKey(
	run protocol.TestRun,
	columns []htmlMatrixColumn,
	perDeviceCounter map[string]map[string]int,
) string {
	trimmedName := strings.TrimSpace(run.CaseName)
	if strings.HasPrefix(trimmedName, "[Setup]") {
		return "setup:" + run.CaseID
	}
	if strings.HasPrefix(trimmedName, "[Teardown]") {
		return "teardown:" + run.CaseID
	}
	if perDeviceCounter[run.DeviceSerial] == nil {
		perDeviceCounter[run.DeviceSerial] = make(map[string]int)
	}
	occ := perDeviceCounter[run.DeviceSerial][run.CaseID]
	perDeviceCounter[run.DeviceSerial][run.CaseID] = occ + 1

	// Match pre-seeded "case:<idx>:<caseId>" slot deterministically on the Nth occurrence of this CaseID on this device.
	seen := 0
	for _, col := range columns {
		if strings.HasPrefix(col.Key, "case:") && strings.HasSuffix(col.Key, ":"+run.CaseID) {
			if seen == occ {
				return col.Key
			}
			seen++
		}
	}
	return fmt.Sprintf("run_case:%s:%d", run.CaseID, occ)
}

func cssClassForStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case protocol.TestRunStatusPassed, protocol.StepStatusPass:
		return "status-pass"
	case protocol.StepStatusHealed:
		return "status-heal"
	case protocol.TestRunStatusFailed, protocol.StepStatusFail:
		return "status-fail"
	case protocol.TestRunStatusRunning:
		return "status-run"
	default:
		return "status-skip"
	}
}

func formatDurationMillis(startMs, finishMs int64) string {
	if startMs <= 0 || finishMs <= 0 || finishMs < startMs {
		return "--"
	}
	diff := finishMs - startMs
	if diff < 1000 {
		return fmt.Sprintf("%d ms", diff)
	}
	return fmt.Sprintf("%.2f s", float64(diff)/1000.0)
}

func formatUnixMillisUTC8(ms int64) string {
	if ms <= 0 {
		return "--"
	}
	loc := time.FixedZone("UTC+8", 8*3600)
	return time.UnixMilli(ms).In(loc).Format("2006-01-02 15:04:05")
}

// buildSafeDataImageURL strictly validates that rawB64 consists exclusively of Base64 characters
// before constructing a safe data:image/...;base64 URI for html/template.
func buildSafeDataImageURL(rawB64 string) (template.URL, bool) {
	cleaned := strings.TrimSpace(rawB64)
	if cleaned == "" {
		return "", false
	}
	// Strip optional data:image/(png|jpeg|webp);base64, prefix if already present, then re-validate payload strictly.
	mime := "image/png"
	if idx := strings.Index(cleaned, ";base64,"); idx > 0 {
		prefix := strings.ToLower(cleaned[:idx])
		switch prefix {
		case "data:image/jpeg", "data:image/jpg":
			mime = "image/jpeg"
		case "data:image/webp":
			mime = "image/webp"
		case "data:image/png":
			mime = "image/png"
		default:
			return "", false
		}
		cleaned = strings.TrimSpace(cleaned[idx+len(";base64,"):])
	} else if strings.HasPrefix(cleaned, "/9j/") {
		mime = "image/jpeg"
	}

	if cleaned == "" || !isStrictBase64Alphabet(cleaned) {
		return "", false
	}
	return template.URL("data:" + mime + ";base64," + cleaned), true
}

func isStrictBase64Alphabet(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphaNum := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		isSymbol := c == '+' || c == '/' || c == '=' || c == '-' || c == '_'
		isWhitespace := c == '\n' || c == '\r'
		if !isAlphaNum && !isSymbol && !isWhitespace {
			return false
		}
	}
	return true
}
