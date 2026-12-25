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

type AppQuestion struct {
	Name string `json:"name"`
	TemplateQuestion
	Answer   string `json:"answer,omitempty"`
	Answered bool   `json:"answered"`
}

func (p *DeploymentPlan) Questions() []AppQuestion {
	questions := []AppQuestion{}
	for _, x := range p.Template.Variables {
		if x.Ask == nil {
			continue
		}
		q := AppQuestion{Name: x.Name, TemplateQuestion: *x.Ask}
		if q.Answer, q.Answered = p.Answers[x.Name]; q.Type == QuestionPassword {
			q.Answer = ""
		}
		questions = append(questions, q)
	}
	return questions
}

type AppStep struct {
	Title string      `json:"title"`
	Text  string      `json:"text,omitempty"`
	Open  string      `json:"open,omitempty"`
	Show  []AppSecret `json:"show,omitempty"`
}

type AppSecret struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (p *DeploymentPlan) FirstSteps(domains []AppDomain) []AppStep {
	urls := map[string]string{}
	for _, d := range domains {
		urls[d.Name] = d.URL()
	}
	steps := []AppStep{}
	for _, s := range p.Template.Next {
		step := AppStep{Title: s.Title, Text: s.Text, Open: urls[s.Open]}
		for _, name := range s.Show {
			step.Show = append(step.Show, AppSecret{Name: name, Value: p.Secrets[name]})
		}
		steps = append(steps, step)
	}
	return steps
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
