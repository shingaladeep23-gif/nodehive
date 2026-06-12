// Package harness is the sanctioned boot seam for the QA test estate
// (mirrors controlplane/harness): it re-exports the nodehived modules the
// agent e2e suite assembles, without exposing /agent/internal to /qa.
// Production wiring lives in cmd/nodehived; tests substitute the host-OS
// seams (Virt/Net/Probe) with fakes.
package harness

import (
	"context"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/enroll"
	"nodehive/agent/internal/executor"
	"nodehive/agent/internal/heartbeat"
	"nodehive/agent/internal/journal"
	"nodehive/agent/internal/pipeline"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wire"
)

type (
	Config    = config.Config
	ImageSpec = config.ImageSpec
	GPUSpec   = config.GPUSpec

	Identity = enroll.Identity

	Client           = wire.Client
	CreatePayload    = wire.CreatePayload
	DeletePayload    = wire.DeletePayload
	RebootPayload    = wire.RebootPayload
	ExpectedInstance = wire.ExpectedInstance
	DriftEntry       = wire.DriftEntry

	Journal      = journal.Journal
	JournalEntry = journal.Entry

	Deps         = pipeline.Deps
	Virt         = pipeline.Virt
	Net          = pipeline.Net
	Probe        = pipeline.Probe
	StepRecorder = pipeline.StepRecorder

	Executor    = executor.Executor
	Beater      = heartbeat.Beater
	Sources     = heartbeat.Sources
	Drift       = heartbeat.Drift
	Expectation = heartbeat.Expectation
)

// ErrDomainMissing is the sentinel fakes return for absent domains.
var ErrDomainMissing = virtshim.ErrDomainMissing

func Register(ctx context.Context, cfg Config, wgPubkey, agentVersion string) (Identity, string, error) {
	return enroll.Register(ctx, cfg, wgPubkey, agentVersion)
}

func LoadIdentity(stateDir string) (Identity, string, bool, error) {
	return enroll.Load(stateDir)
}

func OpenJournal(dir string) (*Journal, error) {
	return journal.Open(dir)
}
