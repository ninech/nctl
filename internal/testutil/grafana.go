package testutil

import (
	runtimev1 "github.com/crossplane/crossplane-runtime/apis/common/v1"
	observability "github.com/ninech/apis/observability/v1alpha1"
)

func Grafana(name, project string) *observability.Grafana {
	return &observability.Grafana{
		Name:      name,
		Namespace: project,
		Spec: observability.GrafanaSpec{
			ResourceSpec: runtimev1.ResourceSpec{},
			ForProvider:  observability.GrafanaParameters{},
		},
	}
}
