package update

import (
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	storage "github.com/ninech/apis/storage/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/api/gitinfo"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestApplication(t *testing.T) {
	t.Parallel()

	initialSize := apps.ApplicationSize("micro")

	dummyRSAKey, err := testutil.GenerateRSAPrivateKey()
	if err != nil {
		t.Fatal(err)
	}

	gitInfoService := testutil.NewGitInformationService(t)
	gitInfoService.Start()
	defer gitInfoService.Close()

	existingApp := &apps.Application{
		Name:      "some-name",
		Namespace: testutil.DefaultProject,
		Spec: apps.ApplicationSpec{
			ForProvider: apps.ApplicationParameters{
				Git: apps.ApplicationGitConfig{
					GitTarget: apps.GitTarget{
						URL:      "https://git.example.org",
						SubPath:  "path/to/app",
						Revision: "main",
					},
				},
				Hosts: []string{"one.example.org"},
				Config: apps.Config{
					Size:            initialSize,
					Replicas:        new(int32(1)),
					Port:            new(int32(1337)),
					Env:             application.EnvVarsFromMap(map[string]string{"foo": "bar", "poo": "blue"}),
					EnableBasicAuth: new(false),
					DeployJob: &apps.DeployJob{
						Command: "date",
						Name:    "print-date",
						Retries: new(int32(2)),
						Timeout: &metav1.Duration{Duration: time.Minute},
					},
				},
				BuildEnv: application.EnvVarsFromMap(map[string]string{"BP_ENVIRONMENT_VARIABLE": "some-value"}),
			},
		},
	}

	cases := map[string]struct {
		orig                          *apps.Application
		gitAuth                       *gitinfo.Auth
		cmd                           applicationCmd
		checkApp                      func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application)
		checkSecret                   func(t *testing.T, cmd applicationCmd, authSecret *corev1.Secret)
		verifyRequest                 func(t *testing.T, p testutil.GitInfoServiceParsed)
		gitInformationServiceResponse testutil.GitInformationServiceResponse
		errorExpected                 bool
	}{
		"change port": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Port: new(int32(1234)),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(*cmd.Port, *updated.Spec.ForProvider.Config.Port)
			},
		},
		"port is unchanged when updating unrelated field": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Size: new("newsize"),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(*orig.Spec.ForProvider.Config.Port, *updated.Spec.ForProvider.Config.Port)
				is.NotEqual(orig.Spec.ForProvider.Config.Size, updated.Spec.ForProvider.Config.Size)
			},
		},
		"all field updates": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL:      new("https://newgit.example.org"),
					SubPath:  new("new/path"),
					Revision: new("some-change"),
				},
				Size:           new("newsize"),
				Port:           new(int32(1234)),
				HealthProbe:    &healthProbe{PeriodSeconds: new(int32(7)), Path: new("/he")},
				Replicas:       new(int32(999)),
				Hosts:          &[]string{"one.example.org", "two.example.org"},
				Env:            map[string]string{"bar": "zoo"},
				SensitiveEnv:   map[string]string{"secret": "orange"},
				BuildEnv:       map[string]string{"BP_GO_TARGETS": "./cmd/web-server"},
				BasicAuth:      new(true),
				AllowedCIDRs:   &[]meta.IPv4CIDR{"203.0.113.0/24"},
				RequestTimeout: new(30 * time.Minute),
				DeployJob: &deployJob{
					Command: new("exit 0"), Name: new("exit"),
					Retries: new(int32(1)), Timeout: ptr.To(time.Minute * 5),
				},
				SkipRepoAccessCheck: true,
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(*cmd.Git.URL, updated.Spec.ForProvider.Git.URL)
				is.Equal(*cmd.Git.SubPath, updated.Spec.ForProvider.Git.SubPath)
				is.Equal(*cmd.Git.Revision, updated.Spec.ForProvider.Git.Revision)
				is.Equal(apps.ApplicationSize(*cmd.Size), updated.Spec.ForProvider.Config.Size)
				is.Equal(*cmd.Port, *updated.Spec.ForProvider.Config.Port)
				is.Equal(cmd.HealthProbe.PeriodSeconds, updated.Spec.ForProvider.Config.HealthProbe.PeriodSeconds)
				is.Equal(*cmd.HealthProbe.Path, updated.Spec.ForProvider.Config.HealthProbe.HTTPGet.Path)
				is.Equal(*cmd.Replicas, *updated.Spec.ForProvider.Config.Replicas)
				is.Equal(*cmd.BasicAuth, *updated.Spec.ForProvider.Config.EnableBasicAuth)
				is.Equal(*cmd.Hosts, updated.Spec.ForProvider.Hosts)
				is.Equal(*cmd.AllowedCIDRs, updated.Spec.ForProvider.Config.AllowedCIDRs)
				is.Equal(*cmd.RequestTimeout, updated.Spec.ForProvider.Config.RequestTimeout.Duration)
				is.Equal(application.UpdateEnvVars(existingApp.Spec.ForProvider.Config.Env, cmd.Env, cmd.SensitiveEnv, nil), updated.Spec.ForProvider.Config.Env)
				is.Equal(application.UpdateEnvVars(existingApp.Spec.ForProvider.BuildEnv, cmd.BuildEnv, cmd.SensitiveBuildEnv, nil), updated.Spec.ForProvider.BuildEnv)

				secretKeyEnv := application.EnvVarByName(updated.Spec.ForProvider.Config.Env, "secret")
				is.NotNil(secretKeyEnv, "secret environment variable should exist")
				is.NotNil(secretKeyEnv.Sensitive)
				is.Equal("orange", secretKeyEnv.Value)
				is.True(*secretKeyEnv.Sensitive)

				is.Equal(*cmd.DeployJob.Command, updated.Spec.ForProvider.Config.DeployJob.Command)
				is.Equal(*cmd.DeployJob.Name, updated.Spec.ForProvider.Config.DeployJob.Name)
				is.Equal(*cmd.DeployJob.Timeout, updated.Spec.ForProvider.Config.DeployJob.Timeout.Duration)
				is.Equal(*cmd.DeployJob.Retries, *updated.Spec.ForProvider.Config.DeployJob.Retries)
				// Retry Release/Build should be not set by default:
				is.Nil(application.EnvVarByName(updated.Spec.ForProvider.Config.Env, ReleaseTrigger))
				is.Nil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"unset replicas": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				UnsetReplicas: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.NotNil(orig.Spec.ForProvider.Config.Replicas)
				is.Nil(updated.Spec.ForProvider.Config.Replicas)
			},
		},
		"unset allowed cidrs": {
			orig: func() *apps.Application {
				a := existingApp.DeepCopy()
				a.Spec.ForProvider.Config.AllowedCIDRs = []meta.IPv4CIDR{"203.0.113.0/24"}
				return a
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				UnsetAllowedCIDRs: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.NotNil(orig.Spec.ForProvider.Config.AllowedCIDRs)
				is.Nil(updated.Spec.ForProvider.Config.AllowedCIDRs)
			},
		},
		"unset request timeout": {
			orig: func() *apps.Application {
				a := existingApp.DeepCopy()
				a.Spec.ForProvider.Config.RequestTimeout = &metav1.Duration{Duration: 30 * time.Minute}
				return a
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				UnsetRequestTimeout: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.NotNil(orig.Spec.ForProvider.Config.RequestTimeout)
				is.Nil(updated.Spec.ForProvider.Config.RequestTimeout)
			},
		},
		"replicas unchanged when unset flag is false": {
			orig:          existingApp,
			errorExpected: true,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				UnsetReplicas: new(false),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(orig.Spec.ForProvider.Config.Replicas, updated.Spec.ForProvider.Config.Replicas)
			},
		},
		"reset custom health probe": {
			orig: func() *apps.Application {
				a := existingApp
				a.Spec.ForProvider.Config.HealthProbe = &apps.Probe{
					HTTPGet: &apps.HTTPGetAction{
						Path: "/healthz",
					},
					PeriodSeconds: new(int32(9)),
				}
				return a
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				DeleteHealthProbe: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Empty(updated.Spec.ForProvider.Config.HealthProbe)
			},
		},
		"no-op when delete custom health probe set false": {
			errorExpected: true,
			orig: func() *apps.Application {
				a := existingApp
				a.Spec.ForProvider.Config.HealthProbe = &apps.Probe{
					HTTPGet: &apps.HTTPGetAction{
						Path: "/healthz",
					},
					PeriodSeconds: new(int32(9)),
				}
				return a
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				DeleteHealthProbe: new(false),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(*orig.Spec.ForProvider.Config.HealthProbe.PeriodSeconds, *updated.Spec.ForProvider.Config.HealthProbe.PeriodSeconds)
				is.Equal(orig.Spec.ForProvider.Config.HealthProbe.HTTPGet.Path, updated.Spec.ForProvider.Config.HealthProbe.HTTPGet.Path)
			},
		},
		"reset env variable": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				DeleteEnv: []string{"foo"},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				foundFoo := false
				for _, env := range updated.Spec.ForProvider.Config.Env {
					if env.Name == "foo" {
						foundFoo = true
					}
				}
				is.False(foundFoo)
				is.NotEmpty(updated.Spec.ForProvider.BuildEnv)
			},
		},
		"change multiple env variables at once": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Env: map[string]string{"bar1": "zoo", "bar2": "foo"},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Contains(updated.Spec.ForProvider.Config.Env, apps.EnvVar{Name: "bar1", Value: "zoo"})
				is.Contains(updated.Spec.ForProvider.Config.Env, apps.EnvVar{Name: "bar2", Value: "foo"})
				is.Contains(updated.Spec.ForProvider.Config.Env, apps.EnvVar{Name: "foo", Value: "bar"})
			},
		},
		"reset build env variable": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				DeleteBuildEnv: []string{"BP_ENVIRONMENT_VARIABLE"},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Empty(updated.Spec.ForProvider.BuildEnv)
				is.NotEmpty(updated.Spec.ForProvider.Config.Env)
			},
		},
		"update variable from normal/sensitive": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				SensitiveEnv: map[string]string{"poo": "blue"},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				sensitivePoo := application.EnvVarByName(updated.Spec.ForProvider.Config.Env, "poo")
				is.NotNil(sensitivePoo)
				is.NotNil(sensitivePoo.Sensitive)
				is.True(*sensitivePoo.Sensitive)
			},
		},

		"change basic auth password": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				ChangeBasicAuthPassword: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.NotNil(updated.Spec.ForProvider.BasicAuthPasswordChange)
			},
		},
		"git auth update user/pass": {
			orig: existingApp,
			gitAuth: &gitinfo.Auth{
				Username: new("some-user"),
				Password: new("some-password"),
			},
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					Username: new("new-user"),
					Password: new("new-pass"),
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      existingApp.Spec.ForProvider.Git.URL,
						Branches: []string{existingApp.Spec.ForProvider.Git.Revision},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: existingApp.Spec.ForProvider.Git.Revision,
							Found:             true,
						},
					},
				},
			},
			checkSecret: func(t *testing.T, cmd applicationCmd, authSecret *corev1.Secret) {
				is := require.New(t)
				is.Equal(*cmd.Git.Username, string(authSecret.Data[gitinfo.UsernameSecretKey]))
				is.Equal(*cmd.Git.Password, string(authSecret.Data[gitinfo.PasswordSecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"git auth update ssh key": {
			orig: existingApp,
			gitAuth: &gitinfo.Auth{
				SSHPrivateKey: new("fakekey"),
			},
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					SSHPrivateKey: &dummyRSAKey,
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      existingApp.Spec.ForProvider.Git.URL,
						Branches: []string{existingApp.Spec.ForProvider.Git.Revision},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: existingApp.Spec.ForProvider.Git.Revision,
							Found:             true,
						},
					},
				},
			},
			checkSecret: func(t *testing.T, cmd applicationCmd, authSecret *corev1.Secret) {
				is := require.New(t)
				is.Equal(strings.TrimSpace(*cmd.Git.SSHPrivateKey), string(authSecret.Data[gitinfo.PrivateKeySecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"git auth update creates a secret": {
			orig:    existingApp,
			gitAuth: nil,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					Username: new("new-user"),
					Password: new("new-pass"),
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      existingApp.Spec.ForProvider.Git.URL,
						Branches: []string{existingApp.Spec.ForProvider.Git.Revision},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: existingApp.Spec.ForProvider.Git.Revision,
							Found:             true,
						},
					},
				},
			},
			checkSecret: func(t *testing.T, cmd applicationCmd, authSecret *corev1.Secret) {
				is := require.New(t)
				is.Equal(*cmd.Git.Username, string(authSecret.Data[gitinfo.UsernameSecretKey]))
				is.Equal(*cmd.Git.Password, string(authSecret.Data[gitinfo.PasswordSecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"git auth is unchanged on normal field update": {
			orig: existingApp,
			gitAuth: &gitinfo.Auth{
				SSHPrivateKey: new("fakekey"),
			},
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL: new("https://newgit.example.org"),
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://newgit.example.org",
						Branches: []string{existingApp.Spec.ForProvider.Git.Revision},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: existingApp.Spec.ForProvider.Git.Revision,
							Found:             true,
						},
					},
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(*cmd.Git.URL, updated.Spec.ForProvider.Git.URL)
			},
			checkSecret: func(t *testing.T, cmd applicationCmd, authSecret *corev1.Secret) {
				is := require.New(t)
				is.Equal("fakekey", string(authSecret.Data[gitinfo.PrivateKeySecretKey]))
				is.True(api.IsManagedBy(authSecret.Annotations))
			},
		},
		"disable deploy job": {
			orig: existingApp,
			gitAuth: &gitinfo.Auth{
				SSHPrivateKey: new("fakekey"),
			},
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL: new("https://newgit.example.org"),
				},
				DeployJob: &deployJob{Enabled: new(false)},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://newgit.example.org",
						Branches: []string{existingApp.Spec.ForProvider.Git.Revision},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: existingApp.Spec.ForProvider.Git.Revision,
							Found:             true,
						},
					},
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Nil(updated.Spec.ForProvider.Config.DeployJob)
			},
		},
		"add new scheduled job": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				ScheduledJob: &scheduledJob{
					Name:     new("nightly-backup"),
					Command:  new("./backup.sh"),
					Schedule: new("0 3 * * *"),
					TimeZone: new("Europe/Zurich"),
					Retries:  new(int32(2)),
					Timeout:  ptr.To(10 * time.Minute),
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Len(updated.Spec.ForProvider.Config.ScheduledJobs, 1)
				job := updated.Spec.ForProvider.Config.ScheduledJobs[0]
				is.Equal(*cmd.ScheduledJob.Name, job.Name)
				is.Equal(*cmd.ScheduledJob.Command, job.Command)
				is.Equal(*cmd.ScheduledJob.Schedule, job.Schedule)
				is.Equal(*cmd.ScheduledJob.TimeZone, job.TimeZone)
				is.Equal(*cmd.ScheduledJob.Retries, *job.Retries)
				is.Equal(*cmd.ScheduledJob.Timeout, job.Timeout.Duration)
			},
		},
		"update existing scheduled job": {
			orig: func() *apps.Application {
				a := existingApp.DeepCopy()
				a.Spec.ForProvider.Config.ScheduledJobs = []apps.ScheduledJob{
					{
						Name: "nightly-backup", Command: "./backup.sh",
						Schedule: "0 3 * * *",
						Retries:  new(int32(1)),
						Timeout:  &metav1.Duration{Duration: 5 * time.Minute},
					},
				}
				return a
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				ScheduledJob: &scheduledJob{
					Name:    new("nightly-backup"),
					Retries: new(int32(5)),
					Timeout: ptr.To(20 * time.Minute),
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Len(updated.Spec.ForProvider.Config.ScheduledJobs, 1)
				job := updated.Spec.ForProvider.Config.ScheduledJobs[0]
				is.Equal(*cmd.ScheduledJob.Retries, *job.Retries)
				is.Equal(*cmd.ScheduledJob.Timeout, job.Timeout.Duration)
				is.Equal(orig.Spec.ForProvider.Config.DeployJob, updated.Spec.ForProvider.Config.DeployJob)
			},
		},
		"retry release": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				RetryRelease: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.Config.Env, ReleaseTrigger))
			},
		},
		"do not retry release": {
			errorExpected: true,
			orig:          existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				RetryRelease: new(false),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Nil(application.EnvVarByName(updated.Spec.ForProvider.Config.Env, ReleaseTrigger))
			},
		},
		"retry build": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				RetryBuild: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"do not retry build": {
			errorExpected: true,
			orig:          existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				RetryBuild: new(false),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Nil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"disabling the git repo check works": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL: new("https://newgit.example.org"),
				},
				SkipRepoAccessCheck: true,
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					Error: "repository can not be accessed",
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(*cmd.Git.URL, updated.Spec.ForProvider.Git.URL)
			},
		},
		"an error on the git repo check will lead to an error shown to the user": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL: new("https://newgit.example.org"),
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					Error: "repository can not be accessed",
				},
			},
			errorExpected: true,
		},
		"specifying a non existing branch/tag will be detected": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL:      new("https://newgit.example.org"),
					Revision: new("not-existent"),
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://newgit.example.org",
						Branches: []string{"main"},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: "not-existent",
							Found:             false,
						},
					},
				},
			},
			errorExpected: true,
		},
		"update build type to heroku triggers a build": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				BuildType: new(string(apps.BuildpackStackHeroku)),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(apps.BuildpackStack(apps.BuildpackStackHeroku), updated.Spec.ForProvider.BuildpackStack)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"update build type to paketo triggers a build": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				BuildType: new(string(apps.BuildpackStackPaketo)),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(apps.BuildpackStack(apps.BuildpackStackPaketo), updated.Spec.ForProvider.BuildpackStack)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"deprecated buildpack stack flag still works": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				BuildpackStack: new(string(apps.BuildpackStackPaketo)),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(apps.BuildpackStack(apps.BuildpackStackPaketo), updated.Spec.ForProvider.BuildpackStack)
				is.False(updated.Spec.ForProvider.DockerfileBuild.Enabled)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"not setting buildpack stack does not trigger a build": {
			errorExpected: true,
			orig:          existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Nil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"update language triggers a build": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Language: new("ruby"),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(apps.Language("ruby"), updated.Spec.ForProvider.Language)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"update language to empty triggers a build": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Language: new(""),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal(apps.Language(""), updated.Spec.ForProvider.Language)
				is.NotNil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"switching to dockerfile builds keeps the language and buildpack stack": {
			orig: func() *apps.Application {
				app := existingApp.DeepCopy()
				app.Spec.ForProvider.Language = apps.LanguageRuby
				app.Spec.ForProvider.BuildpackStack = apps.BuildpackStackPaketo
				return app
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				BuildType: new(application.BuildTypeDockerfile),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.True(updated.Spec.ForProvider.DockerfileBuild.Enabled)
				is.Equal(apps.LanguageRuby, updated.Spec.ForProvider.Language)
				is.Equal(apps.BuildpackStack(apps.BuildpackStackPaketo), updated.Spec.ForProvider.BuildpackStack)
			},
		},
		"switching to buildpack builds": {
			orig: func() *apps.Application {
				app := existingApp.DeepCopy()
				app.Spec.ForProvider.DockerfileBuild.Enabled = true
				return app
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Language:  new("ruby"),
				BuildType: new(string(apps.BuildpackStackPaketo)),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.False(updated.Spec.ForProvider.DockerfileBuild.Enabled)
				is.Equal(apps.BuildpackStack(apps.BuildpackStackPaketo), updated.Spec.ForProvider.BuildpackStack)
				is.Equal(apps.LanguageRuby, updated.Spec.ForProvider.Language)
			},
		},
		"not passing the build type keeps the build type": {
			orig: func() *apps.Application {
				app := existingApp.DeepCopy()
				app.Spec.ForProvider.DockerfileBuild.Enabled = true
				return app
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				DockerfileBuild: dockerfileBuild{Path: new("Dockerfile.prod")},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.True(updated.Spec.ForProvider.DockerfileBuild.Enabled)
				is.Equal("Dockerfile.prod", updated.Spec.ForProvider.DockerfileBuild.DockerfilePath)
			},
		},
		"not setting language does not trigger a build": {
			errorExpected: true,
			orig:          existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Nil(application.EnvVarByName(updated.Spec.ForProvider.BuildEnv, BuildTrigger))
			},
		},
		"defaulting to HTTPS when not specifying a scheme in a git URL works": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					URL:      new("github.com/ninech/new-repo"),
					Revision: new("main"),
				},
			},
			gitAuth: &gitinfo.Auth{},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "https://github.com/ninech/new-repo",
						Branches: []string{"main"},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: "main",
							Found:             true,
						},
					},
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal("https://github.com/ninech/new-repo", updated.Spec.ForProvider.Git.URL)
				is.Equal("main", updated.Spec.ForProvider.Git.Revision)
			},
		},
		"add service": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Service: func() []application.NamedServiceReference {
					ref := application.TypedReference{}
					ref.UnmarshalText([]byte("keyvaluestore/my-kvs"))
					return []application.NamedServiceReference{{Name: "cache", Target: ref}}
				}(),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Len(updated.Spec.ForProvider.Services, 1)
				is.Equal("cache", updated.Spec.ForProvider.Services[0].Name)
				is.Equal("my-kvs", updated.Spec.ForProvider.Services[0].Target.Name)
				is.Equal(storage.KeyValueStoreKind, updated.Spec.ForProvider.Services[0].Target.Kind)
			},
		},
		"pause application": {
			orig: existingApp,
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Pause: new(true),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.True(updated.Spec.ForProvider.Paused)
			},
		},
		"unpause application": {
			orig: func() *apps.Application {
				a := existingApp.DeepCopy()
				a.Spec.ForProvider.Paused = true
				return a
			}(),
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Pause: new(false),
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.False(updated.Spec.ForProvider.Paused)
			},
		},
		"existing ssh auth is used when only updating revision": {
			orig: func() *apps.Application {
				a := existingApp.DeepCopy()
				a.Spec.ForProvider.Git.URL = "git@github.com:ninech/some-repo.git"
				return a
			}(),
			gitAuth: &gitinfo.Auth{
				SSHPrivateKey: &dummyRSAKey,
			},
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				Git: &gitConfig{
					Revision: new("v1.2.3"),
				},
			},
			gitInformationServiceResponse: testutil.GitInformationServiceResponse{
				Code: 200,
				Content: apps.GitExploreResponse{
					RepositoryInfo: &apps.RepositoryInfo{
						URL:      "git@github.com:ninech/some-repo.git",
						Branches: []string{"v1.2.3"},
						RevisionResponse: &apps.RevisionResponse{
							RevisionRequested: "v1.2.3",
							Found:             true,
						},
					},
				},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Equal("v1.2.3", updated.Spec.ForProvider.Git.Revision)
			},
			verifyRequest: func(t *testing.T, p testutil.GitInfoServiceParsed) {
				is := require.New(t)
				is.NotNil(p.Request.Auth, "existing SSH key should have been sent to the git info service")
				is.NotEmpty(p.Request.Auth.PrivateKey)
			},
		},
		"delete service": {
			orig: &apps.Application{
				Name:      "some-name",
				Namespace: testutil.DefaultProject,
				Spec: apps.ApplicationSpec{
					ForProvider: apps.ApplicationParameters{
						Git: existingApp.Spec.ForProvider.Git,
						Config: apps.Config{
							Size: initialSize,
						},
						Services: apps.NamedServiceTargetList{
							{
								Name: "cache",
								Target: meta.TypedReference{
									Reference: meta.Reference{Name: "my-kvs", Namespace: testutil.DefaultProject},
									GroupKind: metav1.GroupKind{Group: storage.Group, Kind: storage.KeyValueStoreKind},
								},
							},
						},
					},
				},
			},
			cmd: applicationCmd{
				ResourceCmd: ResourceCmd{
					Name: existingApp.Name,
				},
				DeleteService: []string{"cache"},
			},
			checkApp: func(t *testing.T, cmd applicationCmd, orig, updated *apps.Application) {
				is := require.New(t)
				is.Empty(updated.Spec.ForProvider.Services)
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

			objects := []client.Object{tc.orig}
			if tc.gitAuth != nil {
				secret := gitinfo.NewAuthSecret(tc.orig)
				tc.gitAuth.ApplyToSecret(secret)
				objects = append(objects, secret)
			}
			apiClient := testutil.SetupClient(t,
				testutil.WithObjects(objects...),
			)

			if err := tc.cmd.Run(t.Context(), apiClient); err != nil {
				if tc.errorExpected {
					is.Error(err)
				} else {
					is.NoError(err)
				}
			}

			updated := &apps.Application{}
			if err := apiClient.Get(t.Context(), apiClient.Name(tc.orig.Name), updated); err != nil {
				t.Fatal(err)
			}

			if tc.checkApp != nil {
				tc.checkApp(t, tc.cmd, tc.orig, updated)
			}

			if tc.checkSecret != nil {
				updatedSecret := &corev1.Secret{}
				if err := apiClient.Get(t.Context(), apiClient.Name(tc.orig.Name), updatedSecret); err != nil {
					t.Fatal(err)
				}

				tc.checkSecret(t, tc.cmd, updatedSecret)
			}

			if tc.verifyRequest != nil {
				req, err := gitInfoService.Request()
				is.NoError(err)
				tc.verifyRequest(t, req)
			}
		})
	}
}

// TestApplicationFlags tests the behavior of kong's flag parser when using
// pointers. As we rely on pointers to check if a user supplied a flag we also
// want to test it in case this ever changes in future kong versions.
func TestApplicationFlags(t *testing.T) {
	t.Parallel()

	is := require.New(t)

	nilFlags := &applicationCmd{}
	vars, err := application.KongVars()
	is.NoError(err)
	_, err = kong.Must(nilFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`})
	is.NoError(err)

	is.Nil(nilFlags.Hosts)
	is.Nil(nilFlags.Env)
	is.Nil(nilFlags.BuildEnv)

	emptyFlags := &applicationCmd{}
	_, err = kong.Must(emptyFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--hosts=""`, `--env=`, `--build-env=`})
	is.NoError(err)

	is.NotNil(emptyFlags.Hosts)
	is.NotNil(emptyFlags.Env)
	is.NotNil(emptyFlags.BuildEnv)

	pauseFlags := &applicationCmd{}
	_, err = kong.Must(pauseFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--pause`})
	is.NoError(err)
	is.NotNil(pauseFlags.Pause)
	is.True(*pauseFlags.Pause)

	noPauseFlags := &applicationCmd{}
	_, err = kong.Must(noPauseFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--no-pause`})
	is.NoError(err)
	is.NotNil(noPauseFlags.Pause)
	is.False(*noPauseFlags.Pause)

	is.Nil(nilFlags.BuildType)

	buildTypeFlags := &applicationCmd{}
	_, err = kong.Must(buildTypeFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--build-type=dockerfile`})
	is.NoError(err)
	is.Equal(application.BuildTypeDockerfile, buildTypeFlags.buildType())

	invalidBuildTypeFlags := &applicationCmd{}
	_, err = kong.Must(invalidBuildTypeFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--build-type=docker`})
	is.Error(err)

	deprecatedStackFlags := &applicationCmd{}
	_, err = kong.Must(deprecatedStackFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--buildpack-stack=paketo`})
	is.NoError(err)
	is.Equal(apps.BuildpackStackPaketo, deprecatedStackFlags.buildType())

	xorBuildTypeFlags := &applicationCmd{}
	_, err = kong.Must(xorBuildTypeFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--build-type=dockerfile`, `--buildpack-stack=paketo`})
	is.Error(err)

	unsetReplicasFlags := &applicationCmd{}
	_, err = kong.Must(unsetReplicasFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--unset-replicas`})
	is.NoError(err)
	is.NotNil(unsetReplicasFlags.UnsetReplicas)
	is.True(*unsetReplicasFlags.UnsetReplicas)

	allowedCIDRsFlags := &applicationCmd{}
	_, err = kong.Must(allowedCIDRsFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--allowed-cidrs=203.0.113.0/24,198.51.100.7/32`})
	is.NoError(err)
	is.Equal(&[]meta.IPv4CIDR{"203.0.113.0/24", "198.51.100.7/32"}, allowedCIDRsFlags.AllowedCIDRs)

	xorAllowedCIDRsFlags := &applicationCmd{}
	_, err = kong.Must(xorAllowedCIDRsFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--allowed-cidrs=0.0.0.0/0`, `--unset-allowed-cidrs`})
	is.Error(err)

	requestTimeoutFlags := &applicationCmd{}
	_, err = kong.Must(requestTimeoutFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--request-timeout=10m`})
	is.NoError(err)
	is.Equal(new(10*time.Minute), requestTimeoutFlags.RequestTimeout)

	xorRequestTimeoutFlags := &applicationCmd{}
	_, err = kong.Must(xorRequestTimeoutFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--request-timeout=10m`, `--unset-request-timeout`})
	is.Error(err)

	xorReplicasFlags := &applicationCmd{}
	_, err = kong.Must(xorReplicasFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{`testname`, `--replicas=2`, `--unset-replicas`})
	is.Error(err)

	// repeated delete flags need to accumulate instead of only keeping the
	// last value, which is what kong does for pointers to slices.
	deleteEnvFlags := &applicationCmd{}
	_, err = kong.Must(deleteEnvFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{
		`testname`,
		`--delete-env=FOO`, `--delete-env=BAR,BAZ`,
		`--delete-build-env=FOO`, `--delete-build-env=BAR`,
	})
	is.NoError(err)
	is.Equal([]string{"FOO", "BAR", "BAZ"}, deleteEnvFlags.DeleteEnv)
	is.Equal([]string{"FOO", "BAR"}, deleteEnvFlags.DeleteBuildEnv)

	// the same applies to the env maps.
	envFlags := &applicationCmd{}
	_, err = kong.Must(envFlags, vars, testutil.KongStreams(format.IOStreams{Out: t.Output(), ErrOut: t.Output()})).Parse([]string{
		`testname`,
		`--env=FOO=1`, `--env=BAR=2`,
		`--sensitive-env=FOO=1`, `--sensitive-env=BAR=2`,
		`--build-env=FOO=1`, `--build-env=BAR=2`,
		`--sensitive-build-env=FOO=1`, `--sensitive-build-env=BAR=2`,
	})
	is.NoError(err)
	expectedEnv := map[string]string{"FOO": "1", "BAR": "2"}
	is.Equal(expectedEnv, envFlags.Env)
	is.Equal(expectedEnv, envFlags.SensitiveEnv)
	is.Equal(expectedEnv, envFlags.BuildEnv)
	is.Equal(expectedEnv, envFlags.SensitiveBuildEnv)
}
