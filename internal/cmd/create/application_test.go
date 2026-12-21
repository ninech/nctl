package create

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	runtimev1 "github.com/crossplane/crossplane-runtime/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/pkg/resource"
	"github.com/grafana/loki/v3/pkg/logcli/output"
	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/api/gitinfo"
	"github.com/ninech/nctl/api/log"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

func createTempKeyFile(content string) (string, error) {
	file, err := os.CreateTemp("", "temp-private-ssh-key.*.pem")
	if err != nil {
		return "", err
	}
	_, err = file.WriteString(content)
	if err != nil {
		return "", err
	}
	return file.Name(), nil
}

func TestCreateApplication(t *testing.T) {
	t.Parallel()

	apiClient := testutil.SetupClient(t)

	dummyRSAKey, err := testutil.GenerateRSAPrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	filenameRSAKey, err := createTempKeyFile("   " + dummyRSAKey + "     ")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filenameRSAKey)

	dummyED25519Key, err := testutil.GenerateED25519PrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	filenameED25519Key, err := createTempKeyFile(dummyED25519Key)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filenameED25519Key)

	gitInfoService := testutil.NewGitInformationService(t)
	gitInfoService.Start()
	defer gitInfoService.Close()

	cases := map[string]struct {
		cmd                           applicationCmd
		checkApp                      func(t *testing.T, cmd applicationCmd, app *apps.Application)
		gitInformationServiceResponse testutil.GitInformationServiceResponse
		errorExpected                 bool
	}{
		"without git auth": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "custom-name",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "superbug",
				},
				Size:                new("mini"),
				Hosts:               []string{"custom.example.org", "custom2.example.org"},
				Port:                new(int32(1337)),
				HealthProbe:         healthProbe{PeriodSeconds: int32(7), Path: "/he"},
				Replicas:            42,
				BasicAuth:           new(false),
				AllowedCIDRs:        []meta.IPv4CIDR{"203.0.113.0/24"},
				RequestTimeout:      new(10 * time.Minute),
				Env:                 map[string]string{"hello": "world"},
				BuildEnv:            map[string]string{"BP_GO_TARGETS": "./cmd/web-server"},
				DeployJob:           deployJob{Command: "date", Name: "print-date", Retries: 2, Timeout: time.Minute},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(cmd.Name, app.Name)
				is.Equal(cmd.Git.URL, app.Spec.ForProvider.Git.URL)
				is.Equal(cmd.Git.SubPath, app.Spec.ForProvider.Git.SubPath)
				is.Equal(cmd.Git.Revision, app.Spec.ForProvider.Git.Revision)
				is.Equal(cmd.Hosts, app.Spec.ForProvider.Hosts)
				is.Equal(apps.ApplicationSize(*cmd.Size), app.Spec.ForProvider.Config.Size)
				is.Equal(*cmd.Port, *app.Spec.ForProvider.Config.Port)
				is.Equal(cmd.HealthProbe.PeriodSeconds, *app.Spec.ForProvider.Config.HealthProbe.PeriodSeconds)
				is.Equal(cmd.HealthProbe.Path, app.Spec.ForProvider.Config.HealthProbe.HTTPGet.Path)
				is.Equal(cmd.Replicas, *app.Spec.ForProvider.Config.Replicas)
				is.Equal(*cmd.BasicAuth, *app.Spec.ForProvider.Config.EnableBasicAuth)
				is.Equal(cmd.AllowedCIDRs, app.Spec.ForProvider.Config.AllowedCIDRs)
				is.Equal(*cmd.RequestTimeout, app.Spec.ForProvider.Config.RequestTimeout.Duration)
				is.Equal(application.EnvVarsFromMap(cmd.Env), app.Spec.ForProvider.Config.Env)
				is.Equal(application.EnvVarsFromMap(cmd.BuildEnv), app.Spec.ForProvider.BuildEnv)
				is.Equal(cmd.DeployJob.Command, app.Spec.ForProvider.Config.DeployJob.Command)
				is.Equal(cmd.DeployJob.Name, app.Spec.ForProvider.Config.DeployJob.Name)
				is.Equal(cmd.DeployJob.Timeout, app.Spec.ForProvider.Config.DeployJob.Timeout.Duration)
				is.Equal(cmd.DeployJob.Retries, *app.Spec.ForProvider.Config.DeployJob.Retries)
				is.Nil(app.Spec.ForProvider.Git.Auth)
			},
		},
		"with basic auth": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "basic-auth",
				},
				Size:                new("mini"),
				BasicAuth:           new(true),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(cmd.Name, app.Name)
				is.Equal(apps.ApplicationSize(*cmd.Size), app.Spec.ForProvider.Config.Size)
				is.Equal(*cmd.BasicAuth, *app.Spec.ForProvider.Config.EnableBasicAuth)
			},
		},
		"with scheduled job": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "scheduled-job-app",
				},
				Size: new("mini"),
				ScheduledJob: scheduledJob{
					Name:     "nightly-backup",
					Command:  "./backup.sh",
					Schedule: "0 3 * * *",
					TimeZone: new("Europe/Zurich"),
					Retries:  2,
					Timeout:  10 * time.Minute,
				},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Len(app.Spec.ForProvider.Config.ScheduledJobs, 1)
				job := app.Spec.ForProvider.Config.ScheduledJobs[0]
				is.Equal(cmd.ScheduledJob.Name, job.Name)
				is.Equal(cmd.ScheduledJob.Command, job.Command)
				is.Equal(cmd.ScheduledJob.Schedule, job.Schedule)
				is.Equal(*cmd.ScheduledJob.TimeZone, job.TimeZone)
				is.Equal(cmd.ScheduledJob.Retries, *job.Retries)
				is.Equal(cmd.ScheduledJob.Timeout, job.Timeout.Duration)
			},
		},
		"with user/pass git auth": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Username: new("deploy"),
					Password: new("hunter2"),
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "user-pass-auth",
				},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				authSecret := gitinfo.NewAuthSecret(app)
				if err := apiClient.Get(t.Context(), api.ObjectName(authSecret), authSecret); err != nil {
					t.Fatal(err)
				}

				is.Equal(*cmd.Git.Username, string(authSecret.Data[gitinfo.UsernameSecretKey]))
				is.Equal(*cmd.Git.Password, string(authSecret.Data[gitinfo.PasswordSecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"with ssh key git auth": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:           "https://github.com/ninech/doesnotexist.git",
					SSHPrivateKey: &dummyRSAKey,
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "ssh-key-auth",
				},
				Size:                new("mini"),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				authSecret := gitinfo.NewAuthSecret(app)
				if err := apiClient.Get(t.Context(), api.ObjectName(authSecret), authSecret); err != nil {
					t.Fatal(err)
				}

				is.Equal(strings.TrimSpace(*cmd.Git.SSHPrivateKey), string(authSecret.Data[gitinfo.PrivateKeySecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"with ssh ed25519 key git auth": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:           "https://github.com/ninech/doesnotexist.git",
					SSHPrivateKey: &dummyED25519Key,
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "ssh-key-auth-ed25519",
				},
				Size:                new("mini"),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				authSecret := gitinfo.NewAuthSecret(app)
				if err := apiClient.Get(t.Context(), api.ObjectName(authSecret), authSecret); err != nil {
					t.Fatal(err)
				}

				is.Equal(strings.TrimSpace(*cmd.Git.SSHPrivateKey), string(authSecret.Data[gitinfo.PrivateKeySecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"with ssh key git auth from file": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:                   "https://github.com/ninech/doesnotexist.git",
					SSHPrivateKeyFromFile: new(filenameRSAKey),
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "ssh-key-auth-from-file",
				},
				Size:                new("mini"),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				authSecret := gitinfo.NewAuthSecret(app)
				if err := apiClient.Get(t.Context(), api.ObjectName(authSecret), authSecret); err != nil {
					t.Fatal(err)
				}

				is.Equal(dummyRSAKey, string(authSecret.Data[gitinfo.PrivateKeySecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"with ed25519 ssh key git auth from file": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:                   "https://github.com/ninech/doesnotexist.git",
					SSHPrivateKeyFromFile: new(filenameED25519Key),
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "ssh-key-auth-from-file-ed25519",
				},
				Size:                new("mini"),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				authSecret := gitinfo.NewAuthSecret(app)
				if err := apiClient.Get(t.Context(), api.ObjectName(authSecret), authSecret); err != nil {
					t.Fatal(err)
				}

				is.Equal(strings.TrimSpace(dummyED25519Key), string(authSecret.Data[gitinfo.PrivateKeySecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"with non valid ssh key": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:           "https://github.com/ninech/doesnotexist.git",
					SSHPrivateKey: new("not valid"),
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "ssh-key-auth-non-valid",
				},
				Size:                new("mini"),
				SkipRepoAccessCheck: true,
			},
			errorExpected: true,
		},
		"deploy job empty command": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL: "https://github.com/ninech/doesnotexist.git",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "deploy-job-empty-command",
				},
				Size:                new("mini"),
				DeployJob:           deployJob{Command: "", Name: "print-date", Retries: 2, Timeout: time.Minute},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Nil(app.Spec.ForProvider.Config.DeployJob)
			},
		},
		"deploy job empty name": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL: "https://github.com/ninech/doesnotexist.git",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "deploy-job-empty-name",
				},
				Size:                new("mini"),
				DeployJob:           deployJob{Command: "date", Name: "", Retries: 2, Timeout: time.Minute},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Nil(app.Spec.ForProvider.Config.DeployJob)
			},
		},
		"git-information-service happy path": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "superbug",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "git-information-happy-path",
				},
				Size: new("mini"),
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://github.com/ninech/doesnotexist.git",
						Branches: []string{"main"},
						Tags:     []string{"superbug"},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: "superbug",
							Found:             true,
						},
					},
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(cmd.Name, app.Name)
				is.Equal(cmd.Git.URL, app.Spec.ForProvider.Git.URL)
				is.Equal(cmd.Git.SubPath, app.Spec.ForProvider.Git.SubPath)
				is.Equal(cmd.Git.Revision, app.Spec.ForProvider.Git.Revision)
				is.Equal(apps.ApplicationSize(*cmd.Size), app.Spec.ForProvider.Config.Size)
				is.Nil(app.Spec.ForProvider.Git.Auth)
			},
		},
		"git-information-service received errors": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "superbug",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "git-information-errors",
				},
				Size: new("mini"),
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					Error: "repository does not exist",
				},
			},
			errorExpected: true,
		},
		"git-information-service revision unknown": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "notexistent",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "git-information-unknown-revision",
				},
				Size: new("mini"),
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://github.com/ninech/doesnotexist.git",
						Branches: []string{"main"},
						Tags:     []string{"v1.0"},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: "notexistent",
							Found:             false,
						},
					},
				},
			},
			errorExpected: true,
		},
		"git-information-service has issues": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "notexistent",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "git-information-unknown-revision",
				},
				Size: new("mini"),
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 501,
				Raw:  new("maintenance mode - we will be back soon"),
			},
			errorExpected: true,
		},
		"git URL without proper scheme should be updated to HTTPS on success": {
			cmd: applicationCmd{
				Git: gitConfig{
					URL:      "github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "main",
				},
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "git-information-update-url-to-https",
				},
				Size: new("mini"),
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://github.com/ninech/doesnotexist.git",
						Branches: []string{"main"},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: "main",
							Found:             true,
						},
					},
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(cmd.Name, app.Name)
				is.Equal("https://github.com/ninech/doesnotexist.git", app.Spec.ForProvider.Git.URL)
				is.Equal(cmd.Git.SubPath, app.Spec.ForProvider.Git.SubPath)
				is.Equal(cmd.Git.Revision, app.Spec.ForProvider.Git.Revision)
				is.Equal(apps.ApplicationSize(*cmd.Size), app.Spec.ForProvider.Config.Size)
				is.Nil(app.Spec.ForProvider.Git.Auth)
			},
		},
		"with sensitive env": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: "sensitive-env-test",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					SubPath:  "/my/app",
					Revision: "superbug",
				},
				SensitiveEnv:        map[string]string{"secret": "orange"},
				SensitiveBuildEnv:   map[string]string{"build_secret": "banana"},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				env := application.EnvVarByName(app.Spec.ForProvider.Config.Env, "secret")
				is.NotNil(env)
				is.NotNil(env.Sensitive)
				is.True(*env.Sensitive)
				is.Equal("orange", env.Value)

				buildEnv := application.EnvVarByName(app.Spec.ForProvider.BuildEnv, "build_secret")
				is.NotNil(buildEnv)
				is.NotNil(buildEnv.Sensitive)
				is.True(*buildEnv.Sensitive)
				is.Equal("banana", buildEnv.Value)
			},
		},
		"with heroku build type": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "heroku-stack",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				BuildType:           new(string(apps.BuildpackStackHeroku)),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(apps.BuildpackStackHeroku, app.Spec.ForProvider.BuildpackStack.String())
			},
		},
		"with paketo build type": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "paketo-stack",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				BuildType:           new(string(apps.BuildpackStackPaketo)),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(apps.BuildpackStackPaketo, app.Spec.ForProvider.BuildpackStack.String())
			},
		},
		"with dockerfile build type": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "dockerfile-build-type",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				BuildType:           new(application.BuildTypeDockerfile),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.True(app.Spec.ForProvider.DockerfileBuild.Enabled)
			},
		},
		"with deprecated dockerfile flag": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "deprecated-dockerfile",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				DockerfileBuild:     dockerfileBuild{Enabled: true},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.True(app.Spec.ForProvider.DockerfileBuild.Enabled)
			},
		},
		"with deprecated buildpack stack flag": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "deprecated-stack",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				BuildpackStack:      new(string(apps.BuildpackStackPaketo)),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Equal(apps.BuildpackStackPaketo, app.Spec.ForProvider.BuildpackStack.String())
				is.False(app.Spec.ForProvider.DockerfileBuild.Enabled)
			},
		},
		"without build type defaults to empty": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "no-stack",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Empty(app.Spec.ForProvider.BuildpackStack)
			},
		},
		"with services": {
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Wait: false,
					Name: "with-services",
				},
				Git: gitConfig{
					URL:      "https://github.com/ninech/doesnotexist.git",
					Revision: "main",
				},
				Service: func() []application.NamedServiceReference {
					cache := application.TypedReference{}
					cache.UnmarshalText([]byte("keyvaluestore/my-kvs"))
					db := application.TypedReference{}
					db.UnmarshalText([]byte("mysql/my-db"))
					return []application.NamedServiceReference{
						{Name: "cache", Target: cache},
						{Name: "db", Target: db},
					}
				}(),
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, app *apps.Application) {
				is := require.New(t)
				is.Len(app.Spec.ForProvider.Services, 2)
				// sorted by name
				is.Equal("cache", app.Spec.ForProvider.Services[0].Name)
				is.Equal("my-kvs", app.Spec.ForProvider.Services[0].Target.Name)
				is.Equal("KeyValueStore", app.Spec.ForProvider.Services[0].Target.Kind)
				is.Equal("db", app.Spec.ForProvider.Services[1].Name)
				is.Equal("my-db", app.Spec.ForProvider.Services[1].Target.Name)
				is.Equal("MySQL", app.Spec.ForProvider.Services[1].Target.Kind)
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			is := require.New(t)

			if tc.cmd.GitInformationServiceURL == "" {
				tc.cmd.GitInformationServiceURL = gitInfoService.URL()
			}
			gitInfoService.SetResponse(tc.gitInformationServiceResponse)
			app := tc.cmd.newApplication("default")

			err := tc.cmd.Run(t.Context(), apiClient)
			if tc.errorExpected {
				is.Error(err)
				return
			} else {
				is.NoError(err)
			}

			is.NoError(apiClient.Get(t.Context(), api.ObjectName(app), app))

			tc.checkApp(t, tc.cmd, app)
		})
	}
}

func TestApplicationWait(t *testing.T) {
	t.Parallel()

	cmd := applicationCmd{
		Wait:                true,
		WaitTimeout:         time.Second * 5,
		Name:                "some-name",
		BasicAuth:           new(true),
		SkipRepoAccessCheck: true,
	}
	project := testutil.DefaultProject

	build := &apps.Build{
		Name:      "any-name",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
	}

	release := &apps.Release{
		Name:      "another-name",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
		Spec: apps.ReleaseSpec{
			ForProvider: apps.ReleaseParameters{
				Configuration: apps.Config{
					EnableBasicAuth: new(true),
				}.WithOrigin(apps.ConfigOriginApplication),
			},
		},
	}

	// we are also creating a basic auth secret
	basicAuth := &corev1.Secret{
		Name:      "some-name-basic-auth",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
		Data: map[string][]byte{
			application.BasicAuthUsernameKey: []byte("some-name"),
			application.BasicAuthPasswordKey: []byte("some-password"),
		},
	}

	// throw in a second build/release to ensure it can handle it
	build2 := *build
	build2.Name = build2.Name + "-1"
	release2 := *release
	release2.Name = release2.Name + "-1"

	apiClient := testutil.SetupClient(t, testutil.WithObjects(build, &build2, release, &release2, basicAuth))

	out, err := log.StdOut("default")
	if err != nil {
		t.Fatal(err)
	}

	apiClient.Log = &log.Client{Client: log.NewFake(t, time.Now(), "one", "two"), StdOut: out}

	ctx := t.Context()

	// to test the wait we create a ticker that continuously updates our
	// resources in a goroutine to simulate a controller doing the same
	ticker := time.NewTicker(100 * time.Millisecond)
	done := make(chan bool)
	errors := make(chan error, 1)

	go func() {
		for {
			select {
			case <-done:
				close(errors)
				return
			case <-ticker.C:
				app := &apps.Application{}
				if err := apiClient.Get(ctx, types.NamespacedName{Name: cmd.Name, Namespace: project}, app); err != nil {
					errors <- err
				}

				if err := setResourceCondition(ctx, apiClient, app, runtimev1.ReconcileSuccess()); err != nil {
					errors <- err
				}

				app.Status.AtProvider.Hosts = meta.DNSVerificationStatusEntries{{Name: "host.example.org"}}
				app.Status.AtProvider.CNAMETarget = "some.target.example.org"
				app.Status.AtProvider.BasicAuthSecret = &meta.LocalReference{Name: basicAuth.Name}
				app.Status.AtProvider.LatestRelease = release2.Name
				if err := apiClient.Update(ctx, app); err != nil {
					errors <- err
				}

				if err := setResourceCondition(ctx, apiClient, build, runtimev1.Available()); err != nil {
					errors <- err
				}

				if err := setResourceCondition(ctx, apiClient, &build2, runtimev1.Available()); err != nil {
					errors <- err
				}

				if err := apiClient.Get(ctx, api.ObjectName(build), build); err != nil {
					errors <- err
				}

				build.Status.AtProvider.BuildStatus = buildStatusRunning
				if err := apiClient.Update(ctx, build); err != nil {
					errors <- err
				}

				build.Status.AtProvider.BuildStatus = buildStatusSuccess
				if err := apiClient.Update(ctx, build); err != nil {
					errors <- err
				}

				if err := setResourceCondition(ctx, apiClient, &release2, runtimev1.Available()); err != nil {
					errors <- err
				}

				release.Status.AtProvider.ReleaseStatus = releaseStatusAvailable
				if err := apiClient.Update(ctx, release); err != nil {
					errors <- err
				}
			}
		}
	}()

	if err := cmd.Run(ctx, apiClient); err != nil {
		t.Fatal(err)
	}

	ticker.Stop()
	done <- true

	for err := range errors {
		t.Fatal(err)
	}
}

func TestApplicationBuildFail(t *testing.T) {
	t.Parallel()

	is := require.New(t)
	cmd := applicationCmd{
		Wait:                true,
		WaitTimeout:         time.Second * 5,
		Name:                "some-name",
		SkipRepoAccessCheck: true,
	}
	project := testutil.DefaultProject

	build := &apps.Build{
		Name:      "any-name",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
	}

	client := testutil.SetupClient(t, testutil.WithObjects(build))

	var buf bytes.Buffer
	out, err := output.NewLogOutput(&buf, log.Mode("default"), &output.LogOutputOptions{
		NoLabels: true, ColoredOutput: false, Timezone: time.Local,
	})
	if err != nil {
		t.Fatal(err)
	}

	// fill our logs so we have more than errorLogLines
	logString := "does not compute!"
	buildLog := []string{}
	for range errorLogLines + 30 {
		buildLog = append(buildLog, logString)
	}
	client.Log = &log.Client{Client: log.NewFake(t, time.Now(), buildLog...), StdOut: out}

	ctx := t.Context()

	// to test the wait we create a ticker that continuously updates our
	// resources in a goroutine to simulate a controller doing the same
	ticker := time.NewTicker(100 * time.Millisecond)
	done := make(chan bool)
	errors := make(chan error, 1)

	go func() {
		for {
			select {
			case <-done:
				close(errors)
				return
			case <-ticker.C:
				app := &apps.Application{
					Name:      cmd.Name,
					Namespace: project}

				if err := setResourceCondition(ctx, client, app, runtimev1.ReconcileSuccess()); err != nil {
					errors <- err
				}

				build.Status.AtProvider.BuildStatus = buildStatusError
				if err := client.Update(ctx, build); err != nil {
					errors <- err
				}
			}
		}
	}()

	if err := cmd.Run(ctx, client); err == nil {
		t.Fatal("expected build error, got nil")
	}

	ticker.Stop()
	done <- true

	for err := range errors {
		t.Fatal(err)
	}

	is.Contains(buf.String(), logString)
	is.Equal(testutil.CountLines(buf.String()), errorLogLines)
}

func TestApplicationBuildTimeout(t *testing.T) {
	t.Parallel()

	is := require.New(t)
	cmd := applicationCmd{
		Wait:                true,
		WaitTimeout:         300 * time.Millisecond,
		Name:                "some-name",
		SkipRepoAccessCheck: true,
	}
	project := testutil.DefaultProject

	build := &apps.Build{
		Name:      "any-name",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
	}

	client := testutil.SetupClient(t, testutil.WithObjects(build))

	var buf bytes.Buffer
	out, err := output.NewLogOutput(&buf, log.Mode("default"), &output.LogOutputOptions{
		NoLabels: true, ColoredOutput: false, Timezone: time.Local,
	})
	is.NoError(err)

	// fill our logs so we have more than errorLogLines
	logString := "still building"
	buildLog := []string{}
	for range errorLogLines + 30 {
		buildLog = append(buildLog, logString)
	}
	client.Log = &log.Client{Client: log.NewFake(t, time.Now(), buildLog...), StdOut: out}

	ctx := t.Context()

	// the build reaches "running" and is then repeatedly touched, but never
	// reaches a terminal status, so the wait for it to finish has to time
	// out while a build with a known, non-empty status is known.
	ticker := time.NewTicker(20 * time.Millisecond)
	done := make(chan bool)
	errCh := make(chan error, 1)

	go func() {
		for {
			select {
			case <-done:
				close(errCh)
				return
			case <-ticker.C:
				app := &apps.Application{
					Name:      cmd.Name,
					Namespace: project}
				if err := setResourceCondition(ctx, client, app, runtimev1.ReconcileSuccess()); err != nil {
					errCh <- err
				}

				if err := client.Get(ctx, api.ObjectName(build), build); err != nil {
					errCh <- err
				}
				build.Status.AtProvider.BuildStatus = buildStatusRunning
				if err := client.Update(ctx, build); err != nil {
					errCh <- err
				}
			}
		}
	}()

	runErr := cmd.Run(ctx, client)
	ticker.Stop()
	done <- true
	for e := range errCh {
		t.Fatal(e)
	}

	is.Error(runErr)
	buildErr, ok := errors.AsType[buildError](runErr)
	is.True(ok, "expected a buildError, got %T: %v", runErr, runErr)
	is.True(buildErr.timedOut)
	is.Equal(build.Name, buildErr.Build().Name)
	is.Equal(buildStatusRunning, string(buildErr.Build().Status.AtProvider.BuildStatus))

	is.Contains(buf.String(), logString)
	is.Equal(testutil.CountLines(buf.String()), errorLogLines)
}

func TestApplicationReleaseTimeout(t *testing.T) {
	t.Parallel()

	is := require.New(t)
	cmd := applicationCmd{
		Wait:                true,
		WaitTimeout:         time.Second,
		Name:                "some-name",
		SkipRepoAccessCheck: true,
	}
	project := testutil.DefaultProject

	build := &apps.Build{
		Name:      "any-name",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
	}

	release := &apps.Release{
		Name:      "another-name",
		Namespace: project,
		Labels: map[string]string{
			application.ApplicationNameLabel: cmd.Name,
		},
	}

	client := testutil.SetupClient(t, testutil.WithObjects(build, release))

	var buf bytes.Buffer
	out, err := output.NewLogOutput(&buf, log.Mode("default"), &output.LogOutputOptions{
		NoLabels: true, ColoredOutput: false, Timezone: time.Local,
	})
	is.NoError(err)

	// fill our logs so we have more than errorLogLines
	logString := "still releasing"
	releaseLog := []string{}
	for range errorLogLines + 30 {
		releaseLog = append(releaseLog, logString)
	}
	client.Log = &log.Client{Client: log.NewFake(t, time.Now(), releaseLog...), StdOut: out}

	ctx := t.Context()

	// the build moves through running to success like in TestApplicationWait,
	// but the release is kept at a non-terminal status, so the wait for it
	// to finish has to time out while a release with a known status is known.
	ticker := time.NewTicker(20 * time.Millisecond)
	done := make(chan bool)
	errCh := make(chan error, 1)

	go func() {
		for {
			select {
			case <-done:
				close(errCh)
				return
			case <-ticker.C:
				app := &apps.Application{
					Name:      cmd.Name,
					Namespace: project}
				if err := setResourceCondition(ctx, client, app, runtimev1.ReconcileSuccess()); err != nil {
					errCh <- err
				}

				if err := client.Get(ctx, api.ObjectName(build), build); err != nil {
					errCh <- err
				}
				if build.Status.AtProvider.BuildStatus != buildStatusSuccess {
					if build.Status.AtProvider.BuildStatus == buildStatusRunning {
						build.Status.AtProvider.BuildStatus = buildStatusSuccess
					} else {
						build.Status.AtProvider.BuildStatus = buildStatusRunning
					}
					if err := client.Update(ctx, build); err != nil {
						errCh <- err
					}
				}

				if err := client.Get(ctx, api.ObjectName(release), release); err != nil {
					errCh <- err
				}
				release.Status.AtProvider.ReleaseStatus = "progressing"
				if err := client.Update(ctx, release); err != nil {
					errCh <- err
				}
			}
		}
	}()

	runErr := cmd.Run(ctx, client)
	ticker.Stop()
	done <- true
	for e := range errCh {
		t.Fatal(e)
	}

	is.Error(runErr)
	releaseErr, ok := errors.AsType[releaseError](runErr)
	is.True(ok, "expected a releaseError, got %T: %v", runErr, runErr)
	is.True(releaseErr.timedOut)
	is.Equal(release.Name, releaseErr.Release().Name)
	is.Equal("progressing", string(releaseErr.Release().Status.AtProvider.ReleaseStatus))

	is.Contains(buf.String(), logString)
	is.Equal(testutil.CountLines(buf.String()), errorLogLines)
}

func setResourceCondition(ctx context.Context, apiClient *api.Client, mg resource.Managed, condition runtimev1.Condition) error {
	if err := apiClient.Get(ctx, api.ObjectName(mg), mg); err != nil {
		return err
	}

	mg.SetConditions(condition)
	return apiClient.Update(ctx, mg)
}

// TestApplicationFlags tests that Kong applies the default value for the
// replicas flag when it is not explicitly provided.
func TestApplicationFlags(t *testing.T) {
	t.Parallel()

	is := require.New(t)

	vars, err := application.KongVars()
	is.NoError(err)

	defaultCmd := &applicationCmd{}
	_, err = kong.Must(defaultCmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{
		`test-app`,
		`--git-url=https://github.com/ninech/doesnotexist.git`,
	})
	is.NoError(err)
	is.Equal(int32(application.DefaultReplicas), defaultCmd.Replicas)

	explicitCmd := &applicationCmd{}
	_, err = kong.Must(explicitCmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{
		`test-app`,
		`--git-url=https://github.com/ninech/doesnotexist.git`,
		`--replicas=5`,
	})
	is.NoError(err)
	is.Equal(int32(5), explicitCmd.Replicas)

	buildTypeCmd := &applicationCmd{}
	_, err = kong.Must(buildTypeCmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{
		`test-app`,
		`--git-url=https://github.com/ninech/doesnotexist.git`,
		`--build-type=dockerfile`,
	})
	is.NoError(err)
	is.Equal(application.BuildTypeDockerfile, buildTypeCmd.buildType())

	deprecatedDockerfileCmd := &applicationCmd{}
	_, err = kong.Must(deprecatedDockerfileCmd, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{
		`test-app`,
		`--git-url=https://github.com/ninech/doesnotexist.git`,
		`--dockerfile`,
	})
	is.NoError(err)
	is.Equal(application.BuildTypeDockerfile, deprecatedDockerfileCmd.buildType())

	for _, conflicting := range [][]string{
		{`--build-type=heroku`, `--dockerfile`},
		{`--build-type=dockerfile`, `--buildpack-stack=paketo`},
		{`--dockerfile`, `--buildpack-stack=paketo`},
	} {
		_, err = kong.Must(&applicationCmd{}, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse(append([]string{
			`test-app`,
			`--git-url=https://github.com/ninech/doesnotexist.git`,
		}, conflicting...))
		is.Error(err, conflicting)
	}
}
