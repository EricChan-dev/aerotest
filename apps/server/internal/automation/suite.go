package automation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/EricChan-dev/aerotest/apps/server/internal/auth"
	"github.com/EricChan-dev/aerotest/packages/protocol"
)

// GenerateWebhookToken generates a cryptographically random 32-character hex token for CI webhook triggers.
func GenerateWebhookToken() (string, error) {
	return randomAutoID("", 16)
}

// StartSuiteRun launches an asynchronous multi-device TestSuite execution in the caller's workspace.
func (r *Runner) StartSuiteRun(
	ctx context.Context,
	suiteID string,
	deviceSerials []string,
	triggerSource string,
) (protocol.TestSuiteRun, error) {
	ws := protocol.DefaultWorkspaceID
	if p, ok := auth.PrincipalFromContext(ctx); ok && strings.TrimSpace(p.WorkspaceID) != "" {
		ws = strings.TrimSpace(p.WorkspaceID)
	}
	return r.StartSuiteRunInWorkspace(ctx, ws, suiteID, deviceSerials, triggerSource)
}

type preparedSuiteCase struct {
	tc          protocol.TestCase
	displayName string
}

// StartSuiteRunInWorkspace validates the TestSuite, expands all referenced Setup/Business/Teardown cases,
// reserves workspace concurrency slots, persists an initial RUNNING TestSuiteRun, and orchestrates
// Setup -> Cases -> Teardown sequentially per device across 1..N devices concurrently.
func (r *Runner) StartSuiteRunInWorkspace(
	ctx context.Context,
	workspaceID, suiteID string,
	deviceSerials []string,
	triggerSource string,
) (protocol.TestSuiteRun, error) {
	if r.store == nil || r.ctrl == nil {
		return protocol.TestSuiteRun{}, errors.New("automation: Runner store and controller must not be nil")
	}
	workspaceID = normalizeRunnerWorkspace(workspaceID)
	suiteID = strings.TrimSpace(suiteID)
	if suiteID == "" {
		return protocol.TestSuiteRun{}, errors.New("automation: suiteId must not be empty")
	}

	serials := dedupeSerials(deviceSerials)
	if len(serials) == 0 {
		return protocol.TestSuiteRun{}, errors.New("automation: at least one target device serial is required")
	}

	triggerSource = strings.TrimSpace(triggerSource)
	if triggerSource == "" {
		triggerSource = "manual"
	}

	suite, err := r.store.GetTestSuite(ctx, workspaceID, suiteID)
	if err != nil {
		return protocol.TestSuiteRun{}, err
	}

	caseIDs := make([]string, 0, len(suite.CaseIDs))
	for _, rawID := range suite.CaseIDs {
		if cid := strings.TrimSpace(rawID); cid != "" {
			caseIDs = append(caseIDs, cid)
		}
	}
	if len(caseIDs) == 0 {
		return protocol.TestSuiteRun{}, errors.New("automation: test suite must contain at least one test case")
	}

	projectID := normalizeRunnerProjectID(suite.ProjectID)
	proj := r.loadProjectOrDefault(ctx, workspaceID, projectID)

	loadAndPrepare := func(cid, rolePrefix string) (preparedSuiteCase, error) {
		tc, loadErr := r.store.GetTestCase(ctx, workspaceID, cid)
		if loadErr != nil {
			return preparedSuiteCase{}, fmt.Errorf("automation: suite case %q not found: %w", cid, loadErr)
		}
		if normalizeRunnerProjectID(tc.ProjectID) != projectID {
			return preparedSuiteCase{}, fmt.Errorf("automation: suite case %q belongs to project %q (expected %q)",
				cid, tc.ProjectID, projectID)
		}
		expanded, expErr := r.expandTestCaseSteps(ctx, workspaceID, tc)
		if expErr != nil {
			return preparedSuiteCase{}, expErr
		}
		tc.Steps = expanded
		disp := tc.Name
		if rolePrefix != "" {
			disp = fmt.Sprintf("[%s] %s", rolePrefix, tc.Name)
		}
		return preparedSuiteCase{
			tc:          tc,
			displayName: disp,
		}, nil
	}

	var setupCase *preparedSuiteCase
	if setupID := strings.TrimSpace(suite.SetupCaseID); setupID != "" {
		prep, prepErr := loadAndPrepare(setupID, "Setup")
		if prepErr != nil {
			return protocol.TestSuiteRun{}, prepErr
		}
		setupCase = &prep
	}

	businessCases := make([]preparedSuiteCase, 0, len(caseIDs))
	for _, cid := range caseIDs {
		prep, prepErr := loadAndPrepare(cid, "")
		if prepErr != nil {
			return protocol.TestSuiteRun{}, prepErr
		}
		businessCases = append(businessCases, prep)
	}

	var teardownCase *preparedSuiteCase
	if tdID := strings.TrimSpace(suite.TeardownCaseID); tdID != "" {
		prep, prepErr := loadAndPrepare(tdID, "Teardown")
		if prepErr != nil {
			return protocol.TestSuiteRun{}, prepErr
		}
		teardownCase = &prep
	}

	devs := make([]protocol.DeviceSnapshot, 0, len(serials))
	for _, ser := range serials {
		d, dErr := r.ctrl.GetDevice(ctx, workspaceID, ser)
		if dErr != nil {
			return protocol.TestSuiteRun{}, dErr
		}
		devs = append(devs, d)
	}

	releaseAll, err := r.reserveConcurrencySlots(ctx, workspaceID, len(devs))
	if err != nil {
		return protocol.TestSuiteRun{}, err
	}

	srID, err := randomAutoID("srun_", 10)
	if err != nil {
		releaseAll()
		return protocol.TestSuiteRun{}, err
	}

	now := time.Now().UnixMilli()
	sr := protocol.TestSuiteRun{
		ID:            srID,
		WorkspaceID:   workspaceID,
		ProjectID:     projectID,
		SuiteID:       suite.ID,
		SuiteName:     suite.Name,
		TriggerSource: triggerSource,
		DeviceSerials: serials,
		Status:        protocol.TestRunStatusRunning,
		RunIDs:        []string{},
		StartedAt:     now,
	}
	if err := r.store.CreateTestSuiteRun(ctx, sr); err != nil {
		releaseAll()
		return protocol.TestSuiteRun{}, err
	}

	bgBaseCtx := r.buildDetachedWorkerContext(ctx, workspaceID)

	r.mu.Lock()
	if r.closing {
		r.mu.Unlock()
		releaseAll()
		sr.Status = protocol.TestRunStatusFailed
		sr.FinishedAt = time.Now().UnixMilli()
		_ = r.store.UpdateTestSuiteRun(context.Background(), sr)
		return sr, nil
	}
	r.wg.Add(1)
	r.mu.Unlock()

	go func() {
		defer r.wg.Done()

		var (
			srMu       sync.Mutex
			deviceWG   sync.WaitGroup
			anyAborted bool
		)

		recordSubRunStarted := func(runID string) {
			srMu.Lock()
			sr.RunIDs = append(sr.RunIDs, runID)
			sr.TotalRuns++
			cp := cloneSuiteRun(sr)
			srMu.Unlock()
			_ = r.store.UpdateTestSuiteRun(context.Background(), cp)
		}

		recordSubRunFinished := func(finished protocol.TestRun) {
			srMu.Lock()
			if finished.Status == protocol.TestRunStatusPassed {
				sr.PassedRuns++
			} else {
				sr.FailedRuns++
			}
			sr.HealedSteps += finished.HealedSteps
			cp := cloneSuiteRun(sr)
			srMu.Unlock()
			_ = r.store.UpdateTestSuiteRun(context.Background(), cp)
		}

		markDeviceAborted := func() {
			srMu.Lock()
			anyAborted = true
			srMu.Unlock()
		}

		for i := range devs {
			devCopy := devs[i]
			deviceWG.Add(1)
			go func() {
				defer deviceWG.Done()
				defer r.releaseSingleSlot(workspaceID)

				sharedVars := make(map[string]string)
				setupFailed := false

				// 3. Teardown ALWAYS executes in finally order even if Setup or a business case failed!
				defer func() {
					if teardownCase != nil {
						tdRun, tdErr := r.runPreparedCaseOnDeviceSync(
							bgBaseCtx,
							workspaceID,
							proj,
							*teardownCase,
							devCopy,
							sharedVars,
							recordSubRunStarted,
						)
						if tdErr != nil {
							markDeviceAborted()
							return
						}
						recordSubRunFinished(tdRun)
					}
				}()

				// 1. Optional SetupCase
				if setupCase != nil {
					sRun, sErr := r.runPreparedCaseOnDeviceSync(
						bgBaseCtx,
						workspaceID,
						proj,
						*setupCase,
						devCopy,
						sharedVars,
						recordSubRunStarted,
					)
					if sErr != nil {
						setupFailed = true
						markDeviceAborted()
						return
					}
					recordSubRunFinished(sRun)
					if sRun.Status != protocol.TestRunStatusPassed {
						setupFailed = true
						markDeviceAborted()
						// Skip business cases on this device and jump directly to deferred Teardown!
						return
					}
				}

				if setupFailed {
					return
				}

				// 2. Ordered Business Cases
				for _, bc := range businessCases {
					if bgBaseCtx.Err() != nil {
						markDeviceAborted()
						return
					}
					cRun, cErr := r.runPreparedCaseOnDeviceSync(
						bgBaseCtx,
						workspaceID,
						proj,
						bc,
						devCopy,
						sharedVars,
						recordSubRunStarted,
					)
					if cErr != nil {
						markDeviceAborted()
						return
					}
					recordSubRunFinished(cRun)
				}
			}()
		}

		deviceWG.Wait()

		srMu.Lock()
		sr.FinishedAt = time.Now().UnixMilli()
		if sr.FailedRuns == 0 && sr.TotalRuns > 0 && !anyAborted && bgBaseCtx.Err() == nil {
			sr.Status = protocol.TestRunStatusPassed
		} else {
			sr.Status = protocol.TestRunStatusFailed
		}
		finalCopy := cloneSuiteRun(sr)
		srMu.Unlock()

		_ = r.store.UpdateTestSuiteRun(context.Background(), finalCopy)
	}()

	return sr, nil
}

func (r *Runner) runPreparedCaseOnDeviceSync(
	ctx context.Context,
	workspaceID string,
	proj protocol.Project,
	prep preparedSuiteCase,
	dev protocol.DeviceSnapshot,
	sharedVars map[string]string,
	onCreated func(runID string),
) (protocol.TestRun, error) {
	runID, err := randomAutoID("run_", 10)
	if err != nil {
		return protocol.TestRun{}, err
	}
	model := strings.TrimSpace(dev.Model)
	if model == "" {
		model = dev.Serial
	}

	run := protocol.TestRun{
		ID:           runID,
		WorkspaceID:  workspaceID,
		ProjectID:    normalizeRunnerProjectID(prep.tc.ProjectID),
		CaseID:       prep.tc.ID,
		CaseName:     prep.displayName,
		DeviceSerial: dev.Serial,
		DeviceModel:  model,
		Status:       protocol.TestRunStatusRunning,
		TotalSteps:   len(prep.tc.Steps),
		Steps:        []protocol.StepRunResult{},
		StartedAt:    time.Now().UnixMilli(),
	}

	if err := r.store.CreateTestRun(context.Background(), run); err != nil {
		return protocol.TestRun{}, err
	}
	if onCreated != nil {
		onCreated(run.ID)
	}

	finished := r.executeDeviceRunWithEnv(ctx, prep.tc, dev, run, &proj, sharedVars)
	return finished, nil
}

func cloneSuiteRun(sr protocol.TestSuiteRun) protocol.TestSuiteRun {
	cp := sr
	if sr.DeviceSerials != nil {
		cp.DeviceSerials = append([]string(nil), sr.DeviceSerials...)
	}
	if sr.RunIDs != nil {
		cp.RunIDs = append([]string(nil), sr.RunIDs...)
	}
	return cp
}
