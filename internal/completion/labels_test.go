package completion

import (
	"testing"

	apps "github.com/ninech/apis/apps/v1alpha1"
	management "github.com/ninech/apis/management/v1alpha1"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/posener/complete"
	"github.com/stretchr/testify/require"
)

func TestLabelSelectorPredict(t *testing.T) {
	t.Parallel()

	const (
		project = testutil.DefaultProject
		other   = "other"
	)

	one := testutil.Postgres("one", project, "nine-es34")
	one.SetLabels(map[string]string{"env": "prod", "team": "a"})
	two := testutil.Postgres("two", project, "nine-es34")
	two.SetLabels(map[string]string{"env": "prod", "team": "b"})
	unlabeled := testutil.Postgres("three", project, "nine-es34")
	elsewhere := testutil.Postgres("four", other, "nine-es34")
	elsewhere.SetLabels(map[string]string{"env": "dev"})

	client := testutil.SetupClient(t,
		testutil.WithObjects(one, two, unlabeled, elsewhere),
		testutil.WithProjectsFromResources(one, elsewhere),
		testutil.WithDefaultProject(project),
	)

	subcommands := map[string]string{"postgres": "postgres", "pg": "postgres", "mysql": "mysql", "all": "all"}
	argFlags := []string{"--project", "-p", "--selector", "-l"}

	tests := []struct {
		name      string
		completed []string
		want      []string
		wantLog   string
	}{
		{
			name:      "labels of the current project, deduplicated and sorted",
			completed: []string{"postgres", "-l"},
			want:      []string{"env=prod", "team=a", "team=b"},
		},
		{
			name:      "subcommand alias",
			completed: []string{"pg", "-l"},
			want:      []string{"env=prod", "team=a", "team=b"},
		},
		{
			name:      "labels of the selected project",
			completed: []string{"-p", other, "postgres", "-l"},
			want:      []string{"env=dev"},
		},
		{
			name:      "resource without labels",
			completed: []string{"mysql", "-l"},
		},
		{
			name:      "no subcommand",
			completed: []string{"-l"},
			wantLog:   "the command line names no subcommand",
		},
		{
			name:      "subcommand without a resource",
			completed: []string{"all", "-l"},
			wantLog:   "cannot resolve the resource",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			log, logged := newTestLogger(t)
			predictor := newLabelSelector(apiAccess{log, staticClient(client), testProjectFinder(t)}).
				withSubcommands(subcommands).(argFlagScoped).withArgFlags(argFlags)

			got := predictor.Predict(complete.Args{
				All: tt.completed, Completed: tt.completed, LastCompleted: tt.completed[len(tt.completed)-1],
			})
			is.Equal(tt.want, got)
			if tt.wantLog == "" {
				is.Empty(logged.String())
			}
			is.Contains(logged.String(), tt.wantLog)
		})
	}
}

func TestLabelRemovalPredict(t *testing.T) {
	t.Parallel()

	const (
		project = testutil.DefaultProject
		org     = "evilcorp"
	)

	pg := testutil.Postgres("mypg", project, "nine-es34")
	pg.SetLabels(map[string]string{"team": "a", "env": "prod"})
	cfg := &apps.ProjectConfig{
		Name: project, Namespace: project, Labels: map[string]string{"tier": "web"}}
	proj := &management.Project{
		Name: project, Namespace: org, Labels: map[string]string{"cost-center": "42"}}

	client := testutil.SetupClient(t,
		testutil.WithObjects(pg, cfg, proj),
		testutil.WithOrganization(org),
		testutil.WithDefaultProject(project),
		testutil.WithKubeconfig(),
	)

	argFlags := []string{"--project", "-p", "--label"}

	tests := []struct {
		name      string
		resource  string
		completed []string
		want      []string
		wantLog   string
	}{
		{
			name:      "labels of the named resource, sorted",
			resource:  "postgres",
			completed: []string{"mypg", "--label"},
			want:      []string{"env-", "team-"},
		},
		{
			name:      "name after a value taking flag",
			resource:  "postgres",
			completed: []string{"--label", "x=y", "mypg", "--label"},
			want:      []string{"env-", "team-"},
		},
		{
			name:      "project config is named after its project",
			resource:  "project-config",
			completed: []string{"--label"},
			want:      []string{"tier-"},
		},
		{
			name:      "projects are in the organization",
			resource:  "project",
			completed: []string{project, "--label"},
			want:      []string{"cost-center-"},
		},
		{
			name:      "no name",
			resource:  "postgres",
			completed: []string{"--label"},
			wantLog:   "the command line names no resource",
		},
		{
			name:      "unknown name",
			resource:  "postgres",
			completed: []string{"nosuchpg", "--label"},
			wantLog:   "cannot get the resource",
		},
		{
			name:      "unknown resource",
			resource:  "nosuchthing",
			completed: []string{"mypg", "--label"},
			wantLog:   "cannot resolve the resource",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			is := require.New(t)

			log, logged := newTestLogger(t)
			predictor := newLabelRemoval(apiAccess{log, staticClient(client), testProjectFinder(t)}).
				withResource(tt.resource).(argFlagScoped).withArgFlags(argFlags)

			got := predictor.Predict(complete.Args{Completed: tt.completed, LastCompleted: tt.completed[len(tt.completed)-1]})
			if tt.want == nil {
				is.Nil(got)
			} else {
				is.Equal(tt.want, got)
			}
			if tt.wantLog == "" {
				is.Empty(logged.String())
			}
			is.Contains(logged.String(), tt.wantLog)
		})
	}
}

func TestLabelRemovalBindingsCompose(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	registered := newLabelRemoval(apiAccess{})
	argFlags := []string{"-p"}

	first := registered.withResource("postgres").(argFlagScoped).withArgFlags(argFlags)
	second := registered.withArgFlags(argFlags).(resourceScoped).withResource("postgres")

	is.Equal(first, second)
	is.Equal(&labelRemoval{resource: "postgres", argFlags: argFlags}, first)
	is.Equal(newLabelRemoval(apiAccess{}), registered, "binding changed the registered predictor")
}
