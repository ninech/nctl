package update

import (
	"context"
	"fmt"

	"github.com/crossplane/crossplane-runtime/pkg/resource"
	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/flag"
	"github.com/ninech/nctl/internal/format"
)

// Fields whose zero value is a valid input are pointers, to detect whether
// the user set them.
type configCmd struct {
	format.Writer     `hidden:""`
	Size              *string           `help:"Size of the app."`
	Port              *int32            `help:"Port the app is listening on."`
	Replicas          *int32            `help:"Amount of replicas of the running app."`
	Env               map[string]string `help:"Environment variables which are passed to the app at runtime."`
	BasicAuth         *bool             `help:"Enable/Disable basic authentication for applications."`
	AllowedCIDRs      *[]meta.IPv4CIDR  `name:"allowed-cidrs" help:"${allowed_cidrs_help} Applies to all applications of the project which do not set their own networks." xor:"allowed-cidrs"`
	UnsetAllowedCIDRs *bool             `name:"unset-allowed-cidrs" help:"Unset the allowed CIDRs, allowing access from everywhere unless the organization restricts it." xor:"allowed-cidrs"`
	DeployJob         *deployJob        `embed:"" prefix:"deploy-job-"`
	Labels            flag.Labels       `name:"label" placeholder:"KEY=VALUE|KEY-" completion-predictor:"client:label_removal" help:"Label to add or overwrite (KEY=VALUE) or remove (KEY-) on the project configuration. Can be specified multiple times."`
}

func (cmd *configCmd) newUpdater(
	client *api.Client,
	mg resource.Managed,
	kind string,
	f updateFunc,
) *updater {
	return &updater{Writer: cmd.Writer, client: client, mg: mg, kind: kind, updateFunc: f, labels: cmd.Labels}
}

func (cmd *configCmd) Run(ctx context.Context, client *api.Client) error {
	cfg := &apps.ProjectConfig{
		Name:      client.Project,
		Namespace: client.Project,
	}

	upd := cmd.newUpdater(client, cfg, apps.ProjectConfigKind, func(current resource.Managed) error {
		cfg, ok := current.(*apps.ProjectConfig)
		if !ok {
			return fmt.Errorf("resource is of type %T, expected %T", current, apps.ProjectConfig{})
		}

		cmd.applyUpdates(cfg)

		return nil
	})

	return upd.Update(ctx)
}

func (cmd *configCmd) applyUpdates(cfg *apps.ProjectConfig) {
	if cmd.Size != nil {
		cfg.Spec.ForProvider.Config.Size = apps.ApplicationSize(*cmd.Size)
	}
	if cmd.Port != nil {
		cfg.Spec.ForProvider.Config.Port = cmd.Port
	}
	if cmd.Replicas != nil {
		cfg.Spec.ForProvider.Config.Replicas = cmd.Replicas
	}
	if cmd.Env != nil {
		cfg.Spec.ForProvider.Config.Env = application.EnvVarsFromMap(cmd.Env)
	}
	if cmd.BasicAuth != nil {
		cfg.Spec.ForProvider.Config.EnableBasicAuth = cmd.BasicAuth
	}
	if cmd.DeployJob != nil {
		cmd.DeployJob.applyUpdates(&cfg.Spec.ForProvider.Config)
	}
	if cmd.AllowedCIDRs != nil {
		cfg.Spec.ForProvider.Config.AllowedCIDRs = *cmd.AllowedCIDRs
	}
	if cmd.UnsetAllowedCIDRs != nil && *cmd.UnsetAllowedCIDRs {
		cfg.Spec.ForProvider.Config.AllowedCIDRs = nil
	}
}
