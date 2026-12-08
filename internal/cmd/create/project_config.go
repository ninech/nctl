package create

import (
	"context"

	"github.com/crossplane/crossplane-runtime/pkg/resource"
	apps "github.com/ninech/apis/apps/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/flag"
	"github.com/ninech/nctl/internal/format"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// all fields need to be pointers so we can detect if they have been set by
// the user.
type configCmd struct {
	format.Writer `hidden:""`
	Size          string             `help:"Size of the application."`
	Port          *int32             `help:"Port the application is listening on."`
	Replicas      *int32             `help:"Amount of replicas of the running application."`
	Env           *map[string]string `help:"Environment variables which are passed to the application at runtime."`
	BasicAuth     *bool              `help:"Enable/Disable basic authentication for applications."`
	DeployJob     deployJob          `embed:"" prefix:"deploy-job-"`
	Labels        flag.NewLabels     `name:"label" placeholder:"KEY=VALUE" help:"Label to set on the project configuration. Can be specified multiple times. Labels can be used to filter resources with \"get --selector\"."`
}

func (cmd *configCmd) newCreator(
	client *api.Client,
	mg resource.Managed,
	resourceName string,
) *creator {
	return &creator{client: client, mg: mg, kind: resourceName, Writer: cmd.Writer, labels: cmd.Labels}
}

func (cmd *configCmd) Run(ctx context.Context, client *api.Client) error {
	c := cmd.newCreator(client, cmd.newProjectConfig(client.Project), apps.ProjectConfigGroupKind)

	return c.createResource(ctx)
}

func (cmd *configCmd) newProjectConfig(namespace string) *apps.ProjectConfig {
	env := apps.EnvVars{}
	if cmd.Env != nil {
		env = application.EnvVarsFromMap(*cmd.Env)
	}

	var deployJob *apps.DeployJob
	if len(cmd.DeployJob.Command) != 0 && len(cmd.DeployJob.Name) != 0 {
		deployJob = &apps.DeployJob{
			Name:    cmd.DeployJob.Name,
			Command: cmd.DeployJob.Command,
			Retries: new(cmd.DeployJob.Retries),
			Timeout: &metav1.Duration{Duration: cmd.DeployJob.Timeout},
		}
	}

	return &apps.ProjectConfig{
		Name:      namespace,
		Namespace: namespace,
		Spec: apps.ProjectConfigSpec{
			ForProvider: apps.ProjectConfigParameters{
				Config: apps.Config{
					Size:            apps.ApplicationSize(cmd.Size),
					Replicas:        cmd.Replicas,
					Port:            cmd.Port,
					Env:             env,
					EnableBasicAuth: cmd.BasicAuth,
					DeployJob:       deployJob,
				},
			},
		},
	}
}
