package delete

import (
	"context"

	observability "github.com/ninech/apis/observability/v1alpha1"
	"github.com/ninech/nctl/api"
)

type grafanaCmd struct {
	ResourceCmd
}

func (cmd *grafanaCmd) Run(ctx context.Context, client *api.Client) error {
	ctx, cancel := context.WithTimeout(ctx, cmd.WaitTimeout)
	defer cancel()

	grafana := &observability.Grafana{Name: cmd.Name, Namespace: client.Project}
	return cmd.newDeleter(grafana, observability.GrafanaKind).deleteResource(ctx, client, cmd.WaitTimeout, cmd.Wait, cmd.Force)
}
