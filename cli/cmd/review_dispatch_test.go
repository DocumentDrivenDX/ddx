package cmd

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/agent"
	"github.com/DocumentDrivenDX/ddx/internal/bead"
	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	agentlib "github.com/easel/fizeau"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReviewDispatchDoesNotLoadProfileSnapshot proves reviewer dispatch uses
// the already-resolved primary config and never consults Fizeau's catalogs.
// Catalog failures are armed so any accidental query fails the review.
func TestReviewDispatchDoesNotLoadProfileSnapshot(t *testing.T) {
	projectRoot := t.TempDir()
	out, err := exec.Command("git", "init", projectRoot).CombinedOutput()
	require.NoError(t, err, string(out))

	store := bead.NewStore(filepath.Join(projectRoot, ddxroot.DirName))
	require.NoError(t, store.Init(context.Background()))
	require.NoError(t, store.Create(context.Background(), &bead.Bead{
		ID:         "ddx-review-dispatch",
		Title:      "Review dispatch test",
		Acceptance: "1. Review the change",
	}))
	out, err = exec.Command("git", "-C", projectRoot,
		"-c", "user.name=Test", "-c", "user.email=t@example.com",
		"commit", "--allow-empty", "-m", "init").CombinedOutput()
	require.NoError(t, err, string(out))
	rawHead, err := exec.Command("git", "-C", projectRoot, "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	head := strings.TrimSpace(string(rawHead))

	rcfg := config.NewTestConfigForRun(config.TestRunConfigOpts{}).Resolve(config.CLIOverrides{})
	svc := &executeCapturingStub{
		listModelsErr:   fmt.Errorf("model catalog must not be queried"),
		listPoliciesErr: fmt.Errorf("policy catalog must not be queried"),
		executeFn: func(agentlib.ServiceExecuteRequest) (<-chan agentlib.ServiceEvent, error) {
			ch := make(chan agentlib.ServiceEvent, 1)
			ch <- agentlib.ServiceEvent{
				Type: "final",
				Data: []byte(`{"status":"success","final_text":"{\"schema_version\":1,\"verdict\":\"APPROVE\",\"summary\":\"ok\"}"}`),
			}
			close(ch)
			return ch, nil
		},
	}
	reviewer := &agent.DefaultBeadReviewer{
		ProjectRoot:           projectRoot,
		BeadStore:             store,
		Service:               svc,
		PrimaryConfigSnapshot: &rcfg,
	}

	res, err := reviewer.ReviewBead(context.Background(), "ddx-review-dispatch", head, agent.ImplementerRouting{ActualPower: 70})
	require.NoError(t, err)
	require.NotNil(t, res)
	assert.True(t, svc.executeCalled)
	assert.Equal(t, 71, svc.lastReq.MinPower)
	assert.Zero(t, svc.modelQueries)
	assert.Zero(t, svc.policyQueries)
}

type executeCapturingStub struct {
	mu               sync.Mutex
	executeCalled    bool
	lastReq          agentlib.ServiceExecuteRequest
	requests         []agentlib.ServiceExecuteRequest
	executeFn        func(agentlib.ServiceExecuteRequest) (<-chan agentlib.ServiceEvent, error)
	executeContextFn func(context.Context, agentlib.ServiceExecuteRequest) (<-chan agentlib.ServiceEvent, error)
	resolveRouteFn   func(agentlib.RouteRequest) (*agentlib.RouteDecision, error)
	listModels       []agentlib.ModelInfo
	listPolicies     []agentlib.PolicyInfo
	listModelsErr    error
	listPoliciesErr  error
	routeRequests    []agentlib.RouteRequest
	modelFilters     []agentlib.ModelFilter
	modelsPreExec    int
	harnessQueries   int
	providerQueries  int
	modelQueries     int
	policyQueries    int
	healthQueries    int
	statusQueries    int
	recordAttempts   int
}

func (s *executeCapturingStub) Execute(ctx context.Context, req agentlib.ServiceExecuteRequest) (<-chan agentlib.ServiceEvent, error) {
	s.mu.Lock()
	s.executeCalled = true
	s.lastReq = req
	s.requests = append(s.requests, req)
	s.mu.Unlock()
	if s.executeContextFn != nil {
		return s.executeContextFn(ctx, req)
	}
	if s.executeFn != nil {
		return s.executeFn(req)
	}
	ch := make(chan agentlib.ServiceEvent, 1)
	ch <- agentlib.ServiceEvent{Type: "final", Data: []byte(`{"status":"success","final_text":"ok"}`)}
	close(ch)
	return ch, nil
}

func (*executeCapturingStub) Continue(context.Context, agentlib.ServiceContinuationRequest) (<-chan agentlib.ServiceEvent, error) {
	return nil, agentlib.ErrContinuationUnsupported
}

func (*executeCapturingStub) PreparePortableRuntime(context.Context, agentlib.PortableRuntimeRequest) (*agentlib.PortableRuntimeBundle, error) {
	return nil, agentlib.ErrPortableRuntimeClosureIncomplete
}

func (s *executeCapturingStub) ResolveRoute(_ context.Context, req agentlib.RouteRequest) (*agentlib.RouteDecision, error) {
	s.mu.Lock()
	s.routeRequests = append(s.routeRequests, req)
	s.mu.Unlock()
	if s.resolveRouteFn != nil {
		return s.resolveRouteFn(req)
	}
	return nil, fmt.Errorf("routinglint: ResolveRoute called in execution path — violates CONTRACT-003 / ddx-da19756a")
}

func (s *executeCapturingStub) TailSessionLog(_ context.Context, _ string) (<-chan agentlib.ServiceEvent, error) {
	ch := make(chan agentlib.ServiceEvent)
	close(ch)
	return ch, nil
}

func (s *executeCapturingStub) ListHarnesses(_ context.Context) ([]agentlib.HarnessInfo, error) {
	s.mu.Lock()
	s.harnessQueries++
	s.mu.Unlock()
	return []agentlib.HarnessInfo{{Name: "claude", Available: true}, {Name: "agent", Available: true}, {Name: "codex", Available: true}}, nil
}

func (s *executeCapturingStub) ListProviders(_ context.Context) ([]agentlib.ProviderInfo, error) {
	s.mu.Lock()
	s.providerQueries++
	s.mu.Unlock()
	return nil, nil
}

func (s *executeCapturingStub) ListModels(_ context.Context, filter agentlib.ModelFilter) ([]agentlib.ModelInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.executeCalled {
		s.modelsPreExec++
	}
	s.modelQueries++
	s.modelFilters = append(s.modelFilters, filter)
	if s.listModelsErr != nil {
		return nil, s.listModelsErr
	}
	return append([]agentlib.ModelInfo(nil), s.listModels...), nil
}

func (s *executeCapturingStub) ListPolicies(_ context.Context) ([]agentlib.PolicyInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policyQueries++
	if s.listPoliciesErr != nil {
		return nil, s.listPoliciesErr
	}
	return append([]agentlib.PolicyInfo(nil), s.listPolicies...), nil
}

func (s *executeCapturingStub) HealthCheck(_ context.Context, _ agentlib.HealthTarget) error {
	s.mu.Lock()
	s.healthQueries++
	s.mu.Unlock()
	return nil
}

func (s *executeCapturingStub) RecordRouteAttempt(_ context.Context, _ agentlib.RouteAttempt) error {
	s.mu.Lock()
	s.recordAttempts++
	s.mu.Unlock()
	return nil
}

func (s *executeCapturingStub) RouteStatus(_ context.Context) (*agentlib.RouteStatusReport, error) {
	s.mu.Lock()
	s.statusQueries++
	s.mu.Unlock()
	return nil, nil
}

func (s *executeCapturingStub) ListSessionLogs(_ context.Context) ([]agentlib.SessionLogEntry, error) {
	return nil, nil
}

func (s *executeCapturingStub) WriteSessionLog(_ context.Context, _ string, _ io.Writer) error {
	return nil
}

func (s *executeCapturingStub) ReplaySession(_ context.Context, _ string, _ io.Writer) error {
	return nil
}

func (s *executeCapturingStub) UsageReport(_ context.Context, _ agentlib.UsageReportOptions) (*agentlib.UsageReport, error) {
	return nil, nil
}
