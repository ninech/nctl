package get

import (
	"bytes"
	"strings"
	"testing"
	"time"

	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestProjectConfigs(t *testing.T) {
	cases := map[string]struct {
		get                        *Cmd
		project                    string
		createdConfigs             []client.Object
		expectExactMessage         *string
		expectedLineAmountInOutput *int
		errorContains              []string
	}{
		"get configs for all projects": {
			get: &Cmd{
				Format:      full,
				AllProjects: true,
			},
			project: "ns-1",
			createdConfigs: []client.Object{
				fakeProjectConfig(time.Second*10, "ns-1", "ns-1"),
				fakeProjectConfig(time.Second*12, "ns-2", "ns-2"),
				fakeProjectConfig(time.Second*13, "ns-3", "ns-3"),
			},
			// we expect the header line and 3 project configs
			expectedLineAmountInOutput: new(4),
		},
		"get config for current project": {
			get: &Cmd{
				Format: full,
			},
			project: "ns-2",
			createdConfigs: []client.Object{
				fakeProjectConfig(time.Second*10, "ns-2", "ns-2"),
				// we are creating a config in a
				// different project, to test if it is
				// excluded from the output
				fakeProjectConfig(time.Second*10, "ns-3", "ns-3"),
			},
			// header line + 1 project config
			expectedLineAmountInOutput: new(2),
		},
		"no configs existing": {
			get: &Cmd{
				Format: full,
			},
			project:       "ns-3",
			errorContains: []string{`no "ProjectConfigs" found`, `Project: ns-3`},
		},
		"sensitive env var is masked": {
			get: &Cmd{
				Format: full,
			},
			project: "ns-4",
			createdConfigs: []client.Object{
				&apps.ProjectConfig{
					Name:      "ns-4",
					Namespace: "ns-4",
					Spec: apps.ProjectConfigSpec{
						ForProvider: apps.ProjectConfigParameters{
							Config: apps.Config{
								Env: application.EnvVarsFromMap(map[string]string{"poo": "orange"}, application.Sensitive()),
							},
						},
					},
				},
			},
			expectExactMessage: new(
				"PROJECT  NAME  SIZE  REPLICAS  PORT  ENVIRONMENT_VARIABLES  BASIC_AUTH  ALLOWED_CIDRS  REQUEST_TIMEOUT  DEPLOY_JOB  AGE\nns-4     ns-4                        poo=*****              false       <none>         <none>           <none>      292y\n",
			),
		},
		"non-sensitive env var is shown": {
			get: &Cmd{
				Format: full,
			},
			project: "ns-5",
			createdConfigs: []client.Object{
				&apps.ProjectConfig{
					Name:      "ns-5",
					Namespace: "ns-5",
					Spec: apps.ProjectConfigSpec{
						ForProvider: apps.ProjectConfigParameters{
							Config: apps.Config{
								Env: application.EnvVarsFromMap(map[string]string{"goo": "banana"}),
							},
						},
					},
				},
			},
			expectExactMessage: new(
				"PROJECT  NAME  SIZE  REPLICAS  PORT  ENVIRONMENT_VARIABLES  BASIC_AUTH  ALLOWED_CIDRS  REQUEST_TIMEOUT  DEPLOY_JOB  AGE\nns-5     ns-5                        goo=banana             false       <none>         <none>           <none>      292y\n",
			),
		},
		"allowed cidrs are shown": {
			get: &Cmd{
				Format: full,
			},
			project: "ns-6",
			createdConfigs: []client.Object{
				&apps.ProjectConfig{
					Name:      "ns-6",
					Namespace: "ns-6",
					Spec: apps.ProjectConfigSpec{
						ForProvider: apps.ProjectConfigParameters{
							Config: apps.Config{
								AllowedCIDRs: []meta.IPv4CIDR{"203.0.113.0/24", "198.51.100.7/32"},
							},
						},
					},
				},
			},
			expectExactMessage: new(
				"PROJECT  NAME  SIZE  REPLICAS  PORT  ENVIRONMENT_VARIABLES  BASIC_AUTH  ALLOWED_CIDRS                   REQUEST_TIMEOUT  DEPLOY_JOB  AGE\nns-6     ns-6                        <none>                 false       203.0.113.0/24,198.51.100.7/32  <none>           <none>      292y\n",
			),
		},
		"request timeout is shown": {
			get: &Cmd{
				Format: full,
			},
			project: "ns-7",
			createdConfigs: []client.Object{
				&apps.ProjectConfig{
					Name:      "ns-7",
					Namespace: "ns-7",
					Spec: apps.ProjectConfigSpec{
						ForProvider: apps.ProjectConfigParameters{
							Config: apps.Config{
								RequestTimeout: &metav1.Duration{Duration: 10 * time.Minute},
							},
						},
					},
				},
			},
			expectExactMessage: new(
				"PROJECT  NAME  SIZE  REPLICAS  PORT  ENVIRONMENT_VARIABLES  BASIC_AUTH  ALLOWED_CIDRS  REQUEST_TIMEOUT  DEPLOY_JOB  AGE\nns-7     ns-7                        <none>                 false       <none>         10m0s            <none>      292y\n",
			),
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			is := require.New(t)

			apiClient := testutil.SetupClient(t,
				testutil.WithProjectsFromResources(tc.createdConfigs...),
				testutil.WithObjects(tc.createdConfigs...),
				testutil.WithKubeconfig(),
				testutil.WithDefaultProject(tc.project),
				testutil.WithNameIndexFor(&apps.ProjectConfig{}),
			)

			buf := &bytes.Buffer{}
			_ = tc.get.BeforeApply(format.IOStreams{Out: buf, ErrOut: t.Output()})
			cmd := configsCmd{}

			err := cmd.Run(t.Context(), apiClient, tc.get)
			if len(tc.errorContains) > 0 {
				is.Error(err)
				for _, s := range tc.errorContains {
					is.Contains(strings.ToLower(err.Error()), strings.ToLower(s))
				}
				return
			}
			is.NoError(err)
			if tc.expectedLineAmountInOutput != nil {
				is.Equal(*tc.expectedLineAmountInOutput, testutil.CountLines(buf.String()), buf.String())
			}

			if tc.expectExactMessage == nil {
				return
			}
			is.Equal(*tc.expectExactMessage, buf.String(), buf.String())
		})
	}
}

func fakeProjectConfig(
	creationTimeOffset time.Duration,
	name, namespace string,
) *apps.ProjectConfig {
	return &apps.ProjectConfig{
		Name:              name,
		Namespace:         namespace,
		CreationTimestamp: metav1.NewTime(defaultCreationTime.Add(creationTimeOffset)),
		Spec: apps.ProjectConfigSpec{
			ForProvider: apps.ProjectConfigParameters{
				Config: apps.Config{
					Size:     testutil.AppMicro,
					Replicas: new(int32(1)),
					Port:     new(int32(9000)),
					Env:      application.EnvVarsFromMap(map[string]string{"key1": "val1"}),
				},
			},
		},
	}
}
