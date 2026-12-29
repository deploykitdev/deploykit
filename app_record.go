package deploykit

import "slices"

type AppRecordStore interface {
	LoadAppRecord(id AppID) (*AppRecord, error)

	SaveAppRecord(id AppID, record *AppRecord) error

	DeleteAppRecord(id AppID) error
}

type AppSpecStore interface {
	FindSavedApps() ([]AppID, error)

	LoadAppSpec(id AppID) (*AppSpec, error)

	SaveAppSpec(spec *AppSpec) error

	DeleteAppSpec(id AppID) error
}

type AppRecord struct {
	Live    DeploymentID
	Attempt DeploymentID
	Problem *AppProblem
	Late    *LateDeployment

	Good        map[string]string
	GoodVolumes []string
	GoodDomains []DomainSpec

	Begun []string
	Done  []string
}

type LateDeployment struct {
	Problem       *AppProblem
	SlowContainer string
}

type deploymentStage int

const (
	stageNew deploymentStage = iota
	stageStarting
	stageLate
	stageLive
	stageFailed
)

func (r *AppRecord) stageOf(id DeploymentID) deploymentStage {
	switch {
	case r.Attempt == id && r.Problem != nil:
		return stageFailed
	case r.Live == id:
		return stageLive
	case r.Attempt != id:
		return stageNew
	case r.Late != nil:
		return stageLate
	}
	return stageStarting
}

func newLiveRecord(spec *AppSpec) *AppRecord {
	record := &AppRecord{Live: spec.DeploymentID, Good: map[string]string{}, GoodDomains: spec.Domains}
	for i := range spec.Containers {
		c := &spec.Containers[i]
		if c.RunOnce {
			record.Done = append(record.Done, spec.ContainerHash(c))
			continue
		}
		record.Good[c.Name] = spec.ContainerHash(c)
		record.GoodVolumes = append(record.GoodVolumes, c.writableVolumes()...)
	}
	return record
}

func (r *AppRecord) isGood(c *Container) bool { return r.Good[c.Name] == c.Hash }

func (r *AppRecord) madeByAttempt(c *Container) bool {
	return !r.Attempt.IsZero() && r.Attempt == c.DeploymentID && !r.isGood(c)
}

func (r *AppRecord) withBegun(hash string) *AppRecord {
	next := *r
	next.Begun = append(slices.Clone(r.Begun), hash)
	return &next
}

func (r *AppRecord) withoutBegun(hash string) *AppRecord {
	next := *r
	next.Begun = slices.DeleteFunc(slices.Clone(r.Begun), func(h string) bool { return h == hash })
	return &next
}

func (r *AppRecord) withDone(hash string) *AppRecord {
	next := r.withoutBegun(hash)
	next.Done = append(slices.Clone(r.Done), hash)
	return next
}

func (r *AppRecord) keepsLogsOf(c *Container) bool {
	return r.Problem != nil && r.Attempt == c.DeploymentID
}

func (r *AppRecord) writesGoodVolume(c *TemplateContainer) bool {
	return slices.ContainsFunc(r.GoodVolumes, c.writes)
}

func (r *AppRecord) slowContainer() string {
	if r.Late == nil {
		return ""
	}
	return r.Late.SlowContainer
}
