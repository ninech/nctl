package get

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/format"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/duration"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type configsCmd struct{}

func (cmd *configsCmd) Run(ctx context.Context, client *api.Client, get *Cmd) error {
	return get.listPrint(ctx, client, cmd)
}

func (cmd *configsCmd) list() client.ObjectList {
	return &apps.ProjectConfigList{}
}

func (cmd *configsCmd) print(ctx context.Context, client *api.Client, list client.ObjectList, out *output) error {
	projectConfigList := list.(*apps.ProjectConfigList)
	if len(projectConfigList.Items) == 0 {
		return out.notFound(apps.ProjectConfigKind, client.Project)
	}

	switch out.Format {
	case full:
		return printProjectConfigs(projectConfigList.Items, out, true)
	case noHeader:
		return printProjectConfigs(projectConfigList.Items, out, false)
	case yamlOut:
		return format.PrettyPrintObjects(projectConfigList.GetItems(), format.PrintOpts{Out: &out.Writer})
	case jsonOut:
		return format.PrettyPrintObjects(projectConfigList.GetItems(), format.PrintOpts{Out: &out.Writer, Format: format.OutputFormatTypeJSON})
	}

	return nil
}

func printProjectConfigs(configs []apps.ProjectConfig, out *output, header bool) error {
	if header {
		out.writeHeader(
			"NAME",
			"SIZE",
			"REPLICAS",
			"PORT",
			"ENVIRONMENT_VARIABLES",
			"BASIC_AUTH",
			"ALLOWED_CIDRS",
			"REQUEST_TIMEOUT",
			"DEPLOY_JOB",
			"AGE",
		)
	}

	for _, c := range configs {
		// Potential nil pointers. While these fields should never be empty
		// by the time a projectConfig is created, we should probably still check it.

		replicas := ""
		if c.Spec.ForProvider.Config.Replicas != nil {
			replicas = strconv.Itoa(int(*c.Spec.ForProvider.Config.Replicas))
		}

		port := ""
		if c.Spec.ForProvider.Config.Port != nil {
			port = strconv.Itoa(int(*c.Spec.ForProvider.Config.Port))
		}

		basicAuth := false
		if c.Spec.ForProvider.Config.EnableBasicAuth != nil {
			basicAuth = *c.Spec.ForProvider.Config.EnableBasicAuth
		}

		deployJobName := noneText
		if c.Spec.ForProvider.Config.DeployJob != nil {
			deployJobName = c.Spec.ForProvider.Config.DeployJob.Name
		}

		out.writeTabRow(
			c.Namespace,
			c.Name,
			string(c.Spec.ForProvider.Config.Size),
			replicas,
			port,
			envVarToString(c.Spec.ForProvider.Config.Env),
			strconv.FormatBool(basicAuth),
			allowedCIDRsToString(c.Spec.ForProvider.Config.AllowedCIDRs),
			requestTimeoutToString(c.Spec.ForProvider.Config.RequestTimeout),
			deployJobName,
			duration.HumanDuration(time.Since(c.CreationTimestamp.Time)),
		)
	}

	return out.tabWriter.Flush()
}

func envVarToString(envs apps.EnvVars) string {
	if len(envs) == 0 {
		return noneText
	}

	var keyValuePairs []string
	for _, env := range envs {
		if env.Sensitive != nil && *env.Sensitive {
			keyValuePairs = append(keyValuePairs, fmt.Sprintf("%v=*****", env.Name))
		} else {
			keyValuePairs = append(keyValuePairs, fmt.Sprintf("%v=%v", env.Name, env.Value))
		}
	}

	return strings.Join(keyValuePairs, ";")
}

func allowedCIDRsToString(cidrs []meta.IPv4CIDR) string {
	if len(cidrs) == 0 {
		return noneText
	}

	s := make([]string, 0, len(cidrs))
	for _, cidr := range cidrs {
		s = append(s, string(cidr))
	}
	return strings.Join(s, ",")
}

func requestTimeoutToString(d *metav1.Duration) string {
	if d == nil {
		return noneText
	}
	return d.Duration.String()
}
