package create

import (
	"testing"
	"time"

	"github.com/alecthomas/kong"
	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestProjectConfig(t *testing.T) {
	t.Parallel()

	apiClient := testutil.SetupClient(t)

	cases := map[string]struct {
		cmd         configCmd
		project     string
		checkConfig func(t *testing.T, cmd configCmd, cfg *apps.ProjectConfig)
	}{
		"all fields set": {
			cmd: configCmd{
				Size:           string(testutil.AppMini),
				Port:           new(int32(1337)),
				Replicas:       new(int32(42)),
				Env:            &map[string]string{"key1": "val1"},
				BasicAuth:      new(true),
				AllowedCIDRs:   []meta.IPv4CIDR{"203.0.113.0/24"},
				RequestTimeout: new(10 * time.Minute),
				DeployJob: deployJob{
					Command: "exit 0", Name: "exit",
					Retries: 1, Timeout: time.Minute * 5,
				},
			},
			project: "namespace-1",
			checkConfig: func(t *testing.T, cmd configCmd, cfg *apps.ProjectConfig) {
				is := require.New(t)
				is.Equal(apiClient.Project, cfg.Name)
				is.Equal(apps.ApplicationSize(cmd.Size), cfg.Spec.ForProvider.Config.Size)
				is.Equal(*cmd.Port, *cfg.Spec.ForProvider.Config.Port)
				is.Equal(*cmd.Replicas, *cfg.Spec.ForProvider.Config.Replicas)
				is.Equal(*cmd.BasicAuth, *cfg.Spec.ForProvider.Config.EnableBasicAuth)
				is.Equal(cmd.AllowedCIDRs, cfg.Spec.ForProvider.Config.AllowedCIDRs)
				is.Equal(*cmd.RequestTimeout, cfg.Spec.ForProvider.Config.RequestTimeout.Duration)
				is.Equal(application.EnvVarsFromMap(*cmd.Env), cfg.Spec.ForProvider.Config.Env)
				is.Equal(cmd.DeployJob.Command, cfg.Spec.ForProvider.Config.DeployJob.Command)
				is.Equal(cmd.DeployJob.Name, cfg.Spec.ForProvider.Config.DeployJob.Name)
				is.Equal(cmd.DeployJob.Timeout, cfg.Spec.ForProvider.Config.DeployJob.Timeout.Duration)
				is.Equal(cmd.DeployJob.Retries, *cfg.Spec.ForProvider.Config.DeployJob.Retries)
			},
		},
		"some fields not set": {
			cmd: configCmd{
				Size:     string(testutil.AppMicro),
				Replicas: new(int32(1)),
			},
			project: "namespace-2",
			checkConfig: func(t *testing.T, cmd configCmd, cfg *apps.ProjectConfig) {
				is := require.New(t)
				is.Equal(apiClient.Project, cfg.Name)
				is.Equal(apps.ApplicationSize(cmd.Size), cfg.Spec.ForProvider.Config.Size)
				is.Nil(cfg.Spec.ForProvider.Config.Port)
				is.Nil(cfg.Spec.ForProvider.Config.EnableBasicAuth)
				is.Equal(*cmd.Replicas, *cfg.Spec.ForProvider.Config.Replicas)
				is.Empty(cfg.Spec.ForProvider.Config.Env)
				is.Nil(cfg.Spec.ForProvider.Config.DeployJob)
			},
		},
		"all fields not set": {
			cmd:     configCmd{},
			project: "namespace-3",
			checkConfig: func(t *testing.T, cmd configCmd, cfg *apps.ProjectConfig) {
				is := require.New(t)
				is.Equal(apiClient.Project, cfg.Name)
				is.Equal(testutil.AppSizeNotSet, cfg.Spec.ForProvider.Config.Size)
				is.Nil(cfg.Spec.ForProvider.Config.Port)
				is.Nil(cfg.Spec.ForProvider.Config.Replicas)
				is.Empty(cfg.Spec.ForProvider.Config.Env)
				is.Nil(cfg.Spec.ForProvider.Config.EnableBasicAuth)
				is.Nil(cfg.Spec.ForProvider.Config.DeployJob)
				is.Nil(cfg.Spec.ForProvider.Config.AllowedCIDRs)
				is.Nil(cfg.Spec.ForProvider.Config.RequestTimeout)
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			apiClient.Project = tc.project
			cfg := tc.cmd.newProjectConfig(tc.project)

			if err := tc.cmd.Run(t.Context(), apiClient); err != nil {
				t.Fatal(err)
			}

			if err := apiClient.Get(t.Context(), api.ObjectName(cfg), cfg); err != nil {
				t.Fatal(err)
			}

			tc.checkConfig(t, tc.cmd, cfg)
		})
	}
}

// TestCreateConfigWithLabels ensures --label works on create config, which
// does not embed [ResourceCmd].
func TestCreateConfigWithLabels(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	apiClient := testutil.SetupClient(t)

	vars, err := application.KongVars()
	is.NoError(err)
	var cmd configCmd
	_, err = kong.Must(&cmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).
		Parse([]string{"--label", "review-app=true", "--label", "example.com/pr=123"})
	is.NoError(err)
	is.NoError(cmd.Run(t.Context(), apiClient))

	created := &apps.ProjectConfig{}
	is.NoError(apiClient.Get(t.Context(), api.NamespacedName(apiClient.Project, apiClient.Project), created))
	is.Equal(map[string]string{"review-app": "true", "example.com/pr": "123"}, created.GetLabels())
}
