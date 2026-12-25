package deploykit

import (
	"context"
	"time"
)

const MaxRollbacks = 5

type Deployment struct {
	ID    DeploymentID `json:"id"`
	AppID AppID        `json:"appId"`

	Version string      `json:"version"`
	Domains []AppDomain `json:"domains"`
	Ports   []AppPort   `json:"ports"`

	RollbackTo DeploymentID `json:"rollbackTo,omitzero"`
	CreatedBy  UserID       `json:"createdBy,omitzero"`

	Status  DeploymentStatus `json:"status"`
	Problem *AppProblem      `json:"-"`
	HasPlan bool             `json:"hasPlan"`

	CreatedAt time.Time `json:"createdAt"`
	EndedAt   time.Time `json:"endedAt,omitzero"`
}

func (Deployment) IDPrefix() string { return "dep" }

type DeploymentID = ID[Deployment]

type DeploymentStatus string

const (
	DeploymentInProgress DeploymentStatus = "in_progress"
	DeploymentSucceeded  DeploymentStatus = "succeeded"
	DeploymentFailed     DeploymentStatus = "failed"
	DeploymentSuperseded DeploymentStatus = "superseded"
)

func (s DeploymentStatus) Valid() bool {
	switch s {
	case DeploymentInProgress, DeploymentSucceeded, DeploymentFailed, DeploymentSuperseded:
		return true
	}
	return false
}

type DeploymentPlan struct {
	Template *Template         `json:"template"`
	Answers  map[string]string `json:"answers"`
	Secrets  map[string]string `json:"secrets"`
	Needs    map[string]string `json:"needs"`

	Spec *AppSpec `json:"spec"`
}

type DeploymentService interface {
	FindDeploymentByID(ctx context.Context, orgID OrganizationID, id DeploymentID) (*Deployment, error)

	FindDeployments(ctx context.Context, orgID OrganizationID, appID AppID, filter DeploymentFilter) ([]*Deployment, int, error)

	FindDeploymentPlan(ctx context.Context, orgID OrganizationID, id DeploymentID) (*DeploymentPlan, error)

	CreateDeployment(ctx context.Context, orgID OrganizationID, after DeploymentID, next *Deployment, plan *DeploymentPlan) error
}

type DeploymentFilter struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}
