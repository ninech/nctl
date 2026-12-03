package testutil

import (
	management "github.com/ninech/apis/management/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Projects returns projects with the given organization namespace set
func Projects(organization string, names ...string) []client.Object {
	var projects []client.Object
	for _, name := range names {
		projects = append(projects, &management.Project{
			Name:      name,
			Namespace: organization,
			Spec:      management.ProjectSpec{},
		})
	}
	return projects
}
