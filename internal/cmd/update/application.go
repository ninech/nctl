package update

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/crossplane/crossplane-runtime/pkg/resource"
	apps "github.com/ninech/apis/apps/v1alpha1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	"github.com/ninech/nctl/api"
	"github.com/ninech/nctl/api/gitinfo"
	"github.com/ninech/nctl/internal/application"
	"github.com/ninech/nctl/internal/format"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ReleaseTrigger is used to request a new release for the application.
const ReleaseTrigger = "RELEASE_TRIGGER"

// BuildTrigger is used to request a retry-build for the application.
const BuildTrigger = "BUILD_TRIGGER"

// all fields need to be pointers so we can detect if they have been set by
// the user.
type applicationCmd struct {
	ResourceCmd
	Git                     *gitConfig        `embed:"" prefix:"git-"`
	Size                    *string           `help:"Size of the app."`
	Port                    *int32            `help:"Port the app is listening on."`
	HealthProbe             *healthProbe      `embed:"" prefix:"health-probe-"`
	DeleteHealthProbe       *bool             `help:"Delete existing custom health probe."`
	Replicas                *int32            `help:"Amount of replicas of the running app." xor:"replicas"`
	UnsetReplicas           *bool             `help:"Unset the replicas, deferring to other possible configuration layer values (.deploio.yaml, etc)." xor:"replicas"`
	Hosts                   *[]string         `help:"Host names where the application can be accessed. If empty, the application will just be accessible on a generated host name on the deploio.app domain."`
	BasicAuth               *bool             `help:"Enable/Disable basic authentication for the application."`
	ChangeBasicAuthPassword *bool             `help:"Generate a new basic auth password."`
	AllowedCIDRs            *[]meta.IPv4CIDR  `name:"allowed-cidrs" help:"${allowed_cidrs_help}" xor:"allowed-cidrs"`
	UnsetAllowedCIDRs       *bool             `name:"unset-allowed-cidrs" help:"Unset the allowed CIDRs, deferring to other possible configuration layer values (.deploio.yaml, etc)." xor:"allowed-cidrs"`
	RequestTimeout          *time.Duration    `name:"request-timeout" help:"${request_timeout_help}" xor:"request-timeout"`
	UnsetRequestTimeout     *bool             `name:"unset-request-timeout" help:"Unset the request timeout, deferring to other possible configuration layer values (.deploio.yaml, etc)." xor:"request-timeout"`
	Env                     map[string]string `help:"Environment variables which are passed to the app at runtime."`
	SensitiveEnv            map[string]string `help:"Sensitive environment variables which are passed to the app at runtime."`
	DeleteEnv               []string          `help:"Runtime environment variables names which are to be deleted."`

	BuildEnv          map[string]string `help:"Environment variables names which are passed to the app build process."`
	SensitiveBuildEnv map[string]string `help:"Sensitive environment variables names which are passed to the app build process."`
	DeleteBuildEnv    []string          `help:"Build environment variables which are to be deleted."`

	// DeployJob, ScheduledJob and WorkerJob are embedded pointers to
	// structs. Due to the usage of kong these pointers will never be `nil`.
	// So checking for `nil` values can not be used to find out if some of
	// the struct fields have been set.
	DeployJob                *deployJob                          `embed:"" prefix:"deploy-job-"`
	WorkerJob                *workerJob                          `embed:"" prefix:"worker-job-"`
	ScheduledJob             *scheduledJob                       `embed:"" prefix:"scheduled-job-"`
	DeleteWorkerJob          *string                             `help:"Delete a worker job by name."`
	DeleteScheduledJob       *string                             `help:"Delete a scheduled job by name."`
	Service                  []application.NamedServiceReference `sep:"none" help:"Service reference to add/update in the form name=kind/target-name. Repeat the flag to pass more than one service."`
	DeleteService            []string                            `help:"Service reference names to remove."`
	RetryRelease             *bool                               `help:"Retries release for the application." placeholder:"false"`
	RetryBuild               *bool                               `help:"Retries build for the application if set to true." placeholder:"false"`
	Pause                    *bool                               `negatable:"" help:"Pause or unpause the application. Pausing stops all costs."`
	GitInformationServiceURL string                              `help:"URL of the git information service." default:"https://git-info.deplo.io" env:"GIT_INFORMATION_SERVICE_URL" hidden:""`
	SkipRepoAccessCheck      bool                                `help:"Skip the git repository access check." default:"false"`
	Debug                    bool                                `help:"Enable debug messages." default:"false"`
	Language                 *string                             `help:"${app_language_help} Possible values: ${enum}" enum:"ruby,php,python,golang,nodejs,static,"`
	BuildType                *string                             `help:"${app_build_type_help} Changing it triggers a new build, the current release stays active until the new build succeeds. Possible values: ${enum}" enum:"dockerfile,heroku,paketo" xor:"build-type"`
	DockerfileBuild          dockerfileBuild                     `embed:""`

	// Deprecated Flags
	BuildpackStack *string `hidden:"" enum:"paketo,heroku," xor:"build-type"`
}

type gitConfig struct {
	URL                   *string `help:"URL to the Git repository containing the application source. Both HTTPS and SSH formats are supported."`
	SubPath               *string `help:"SubPath is a path in the git repo which contains the application code. If not given, the root directory of the git repo will be used."`
	Revision              *string `help:"Revision defines the revision of the source to deploy the application to. This can be a commit, tag or branch."`
	Username              *string `help:"Username to use when authenticating to the git repository over HTTPS." env:"GIT_USERNAME"`
	Password              *string `help:"Password to use when authenticating to the git repository over HTTPS. In case of GitHub or GitLab, this can also be an access token." env:"GIT_PASSWORD"`
	SSHPrivateKey         *string `help:"Private key in x509 format to connect to the git repository via SSH." env:"GIT_SSH_PRIVATE_KEY"`
	SSHPrivateKeyFromFile *string `help:"Path to a file containing a private key in PEM format to connect to the git repository via SSH." env:"GIT_SSH_PRIVATE_KEY_FROM_FILE" xor:"SSH_KEY" completion-predictor:"local:file"`
}

func (g gitConfig) sshPrivateKey() (*string, error) {
	if g.SSHPrivateKey != nil {
		return application.ValidatePEM(*g.SSHPrivateKey)
	}
	if g.SSHPrivateKeyFromFile == nil {
		return nil, nil
	}
	content, err := os.ReadFile(*g.SSHPrivateKeyFromFile)
	if err != nil {
		return nil, err
	}
	return application.ValidatePEM(string(content))
}

func (g gitConfig) empty() bool {
	return g.URL == nil && g.SubPath == nil &&
		g.Revision == nil && g.Username == nil &&
		g.Password == nil && g.SSHPrivateKey == nil &&
		g.SSHPrivateKeyFromFile == nil
}

type healthProbe struct {
	PeriodSeconds *int32  `help:"How often (in seconds) to perform the custom health probe."`
	Path          *string `help:"URL path on the application's HTTP server used for the custom health probe. The platform performs an HTTP GET on this path to determine health."`
}

type deployJob struct {
	Enabled *bool          `help:"Disables the deploy job if set to false." placeholder:"false"`
	Command *string        `help:"Command to execute before a new release gets deployed. No deploy job will be executed if this is not specified." placeholder:"\"rake db:prepare\""`
	Name    *string        `help:"Name of the deploy job. The deployment will only continue if the job finished successfully." placeholder:"release"`
	Retries *int32         `help:"How many times the job will be restarted on failure." placeholder:"${app_default_deploy_job_retries}"`
	Timeout *time.Duration `help:"Timeout of the job." placeholder:"${app_default_deploy_job_timeout}"`
}

type workerJob struct {
	Name    *string `help:"Name of the worker job to add." placeholder:"worker-1"`
	Command *string `help:"Command to execute to start the worker." placeholder:"\"bundle exec sidekiq\""`
	Size    *string `help:"Size of the worker (defaults to \"${app_default_size}\")." placeholder:"${app_default_size}"`
}

func (job workerJob) changesGiven() bool {
	return job.Command != nil || job.Size != nil
}

type scheduledJob struct {
	Command  *string        `help:"Command to execute to start the scheduled job." placeholder:"\"bundle exec rails runner\""`
	Name     *string        `help:"Name of the scheduled job job to add." placeholder:"scheduled-1"`
	Size     *string        `help:"Size (resources) of the scheduled job (defaults to \"${app_default_size}\")." placeholder:"${app_default_size}"`
	Schedule *string        `help:"Cron notation string for the scheduled job (defaults to \"* * * * *\")." placeholder:"\"* * * * *\""`
	TimeZone *string        `help:"Time zone the schedule is evaluated in, e.g. \"Europe/Zurich\" (defaults to \"UTC\")." placeholder:"Europe/Zurich"`
	Retries  *int32         `help:"How many times the job will be restarted on failure." placeholder:"${app_default_scheduled_job_retries}"`
	Timeout  *time.Duration `help:"Timeout of the job." placeholder:"${app_default_scheduled_job_timeout}"`
}

func (job scheduledJob) changesGiven() bool {
	return job.Command != nil || job.Size != nil || job.Schedule != nil || job.TimeZone != nil || job.Retries != nil || job.Timeout != nil
}

type dockerfileBuild struct {
	Path         *string `name:"dockerfile-path" help:"${app_dockerfile_path_help}" placeholder:"."`
	BuildContext *string `name:"dockerfile-build-context" help:"${app_dockerfile_build_context_help}" placeholder:"."`
}

func (cmd *applicationCmd) Run(ctx context.Context, client *api.Client) error {
	app := &apps.Application{
		Name:      cmd.Name,
		Namespace: client.Project,
	}

	var upd *updater
	upd = cmd.newUpdater(client, app, apps.ApplicationKind, func(current resource.Managed) error {
		app, ok := current.(*apps.Application)
		if !ok {
			return fmt.Errorf("resource is of type %T, expected %T", current, apps.Application{})
		}
		cmd.applyUpdates(app)

		// if there was no change in the git config, we don't have
		// anything to do anymore
		if cmd.Git == nil || cmd.Git.empty() {
			return nil
		}

		sshPrivateKey, err := cmd.Git.sshPrivateKey()
		if err != nil {
			return fmt.Errorf("error when reading SSH private key: %w", err)
		}
		auth := gitinfo.Auth{
			Username:      cmd.Git.Username,
			Password:      cmd.Git.Password,
			SSHPrivateKey: sshPrivateKey,
		}
		userProvidedAuth := cmd.Git.Username != nil || cmd.Git.Password != nil ||
			cmd.Git.SSHPrivateKey != nil || cmd.Git.SSHPrivateKeyFromFile != nil
		if !cmd.SkipRepoAccessCheck {
			gitClient, err := gitinfo.New(cmd.GitInformationServiceURL, client.Token(ctx))
			if err != nil {
				return err
			}
			if !auth.Enabled() {
				// if the auth was not changed but e.g. the branch changes and
				// auth is pre-configured, we need to fetch the existing git
				// auth from the app.
				a, err := gitAuthFromApp(ctx, client, app)
				if err != nil {
					return fmt.Errorf("error reading preconfigured auth secret: %w", err)
				}
				auth = a
			}

			validator := &application.RepositoryValidator{
				Writer: cmd.Writer,
				Auth:   auth,
				Client: gitClient,
				Debug:  cmd.Debug,
			}

			app.Spec.ForProvider.Git.GitTarget, err = validator.Validate(ctx, app.Spec.ForProvider.Git.GitTarget)
			if err != nil {
				return err
			}
		}

		if auth.Enabled() {
			secret := gitinfo.NewAuthSecret(app)
			if err := client.Get(ctx, client.Name(secret.Name), secret); err != nil {
				if errors.IsNotFound(err) {
					auth.ApplyToSecret(secret)
					if err := client.Create(ctx, secret); err != nil {
						return err
					}
					upd.forceUpdate = true
					return nil
				}

				return err
			}

			auth.ApplyToSecret(secret)
			if err := client.Update(ctx, secret); err != nil {
				return err
			}
			if userProvidedAuth {
				upd.forceUpdate = true
			}
		}

		if app.Spec.ForProvider.Config.DeployJob != nil {
			if err := application.ValidateConfig(app.Spec.ForProvider.Config); err != nil {
				return fmt.Errorf("error when validating application config: %w", err)
			}
		}

		return nil
	})
	upd.postUpdateMessage = fmt.Sprintf(
		"if this change triggers a new release, it can take a few minutes to roll out. Check its progress with \"nctl get releases -a %s\"",
		cmd.Name,
	)

	return upd.Update(ctx)
}

func (cmd *applicationCmd) applyUpdates(app *apps.Application) {
	// rebuildNeeded determines if a rebuild trigger should be added
	rebuildNeeded := false
	if cmd.Git != nil {
		if cmd.Git.URL != nil {
			app.Spec.ForProvider.Git.URL = *cmd.Git.URL
		}
		if cmd.Git.SubPath != nil {
			app.Spec.ForProvider.Git.SubPath = *cmd.Git.SubPath
		}
		if cmd.Git.Revision != nil {
			app.Spec.ForProvider.Git.Revision = *cmd.Git.Revision
		}
	}
	if cmd.Size != nil {
		newSize := apps.ApplicationSize(*cmd.Size)
		app.Spec.ForProvider.Config.Size = newSize
	}
	if cmd.Port != nil {
		app.Spec.ForProvider.Config.Port = cmd.Port
	}
	if cmd.HealthProbe != nil {
		cmd.HealthProbe.applyUpdates(&app.Spec.ForProvider.Config)
	}
	if cmd.DeleteHealthProbe != nil && *cmd.DeleteHealthProbe {
		app.Spec.ForProvider.Config.HealthProbe = nil
	}
	if cmd.Replicas != nil {
		app.Spec.ForProvider.Config.Replicas = cmd.Replicas
	}
	if cmd.UnsetReplicas != nil && *cmd.UnsetReplicas {
		app.Spec.ForProvider.Config.Replicas = nil
	}
	if cmd.Hosts != nil {
		app.Spec.ForProvider.Hosts = *cmd.Hosts
	}
	if cmd.BasicAuth != nil {
		app.Spec.ForProvider.Config.EnableBasicAuth = cmd.BasicAuth
	}
	if cmd.ChangeBasicAuthPassword != nil {
		app.Spec.ForProvider.BasicAuthPasswordChange = new(metav1.Now())
	}
	if cmd.AllowedCIDRs != nil {
		app.Spec.ForProvider.Config.AllowedCIDRs = *cmd.AllowedCIDRs
	}
	if cmd.UnsetAllowedCIDRs != nil && *cmd.UnsetAllowedCIDRs {
		app.Spec.ForProvider.Config.AllowedCIDRs = nil
	}
	if cmd.RequestTimeout != nil {
		app.Spec.ForProvider.Config.RequestTimeout = &metav1.Duration{Duration: *cmd.RequestTimeout}
	}
	if cmd.UnsetRequestTimeout != nil && *cmd.UnsetRequestTimeout {
		app.Spec.ForProvider.Config.RequestTimeout = nil
	}
	if cmd.DeployJob != nil {
		cmd.DeployJob.applyUpdates(&app.Spec.ForProvider.Config)
	}
	if cmd.WorkerJob != nil && cmd.WorkerJob.changesGiven() {
		cmd.WorkerJob.applyUpdates(cmd.Writer, &app.Spec.ForProvider.Config)
	}
	if cmd.DeleteWorkerJob != nil {
		deleteWorkerJob(cmd.Writer, *cmd.DeleteWorkerJob, &app.Spec.ForProvider.Config)
	}
	if cmd.ScheduledJob != nil && cmd.ScheduledJob.changesGiven() {
		cmd.ScheduledJob.applyUpdates(cmd.Writer, &app.Spec.ForProvider.Config)
	}
	if cmd.DeleteScheduledJob != nil {
		deleteScheduledJob(cmd.Writer, *cmd.DeleteScheduledJob, &app.Spec.ForProvider.Config)
	}
	if cmd.Language != nil {
		app.Spec.ForProvider.Language = apps.Language(*cmd.Language)
		rebuildNeeded = true
	}

	if cmd.BuildpackStack != nil && len(*cmd.BuildpackStack) != 0 {
		cmd.Warningf("--buildpack-stack is deprecated, use --build-type=%s instead", *cmd.BuildpackStack)
	}

	if buildType := cmd.buildType(); buildType != "" {
		application.ApplyBuildType(app, buildType)
		// switching to dockerfile builds triggers a build by itself, a
		// changed buildpack stack has always been rebuilt explicitly.
		if buildType != application.BuildTypeDockerfile {
			rebuildNeeded = true
		}
	}

	runtimeEnv := cmd.Env
	if runtimeEnv == nil {
		runtimeEnv = make(map[string]string)
	}

	sensitiveRuntimeEnv := cmd.SensitiveEnv
	if sensitiveRuntimeEnv == nil {
		sensitiveRuntimeEnv = make(map[string]string)
	}

	if cmd.RetryRelease != nil && *cmd.RetryRelease {
		runtimeEnv[ReleaseTrigger] = triggerTimestamp()
	}

	app.Spec.ForProvider.Config.Env = application.UpdateEnvVars(app.Spec.ForProvider.Config.Env, runtimeEnv, sensitiveRuntimeEnv, cmd.DeleteEnv)

	// build env vars
	buildEnv := cmd.BuildEnv
	if buildEnv == nil {
		buildEnv = make(map[string]string)
	}

	sensitiveBuildEnv := cmd.SensitiveBuildEnv
	if sensitiveBuildEnv == nil {
		sensitiveBuildEnv = make(map[string]string)
	}

	if (cmd.RetryBuild != nil && *cmd.RetryBuild) || rebuildNeeded {
		buildEnv[BuildTrigger] = triggerTimestamp()
	}

	app.Spec.ForProvider.BuildEnv = application.UpdateEnvVars(
		app.Spec.ForProvider.BuildEnv,
		buildEnv,
		sensitiveBuildEnv,
		cmd.DeleteBuildEnv,
	)
	if cmd.Pause != nil {
		app.Spec.ForProvider.Paused = *cmd.Pause
	}

	if cmd.DockerfileBuild.Path != nil {
		app.Spec.ForProvider.DockerfileBuild.DockerfilePath = *cmd.DockerfileBuild.Path
		warnIfDockerfileNotEnabled(cmd.Writer, app, "path")
	}

	if cmd.DockerfileBuild.BuildContext != nil {
		app.Spec.ForProvider.DockerfileBuild.BuildContext = *cmd.DockerfileBuild.BuildContext
		warnIfDockerfileNotEnabled(cmd.Writer, app, "build context")
	}

	if len(cmd.Service) > 0 || len(cmd.DeleteService) > 0 {
		toAdd := application.ServicesFromReferences(cmd.Service, app.Namespace)
		app.Spec.ForProvider.Services = application.UpdateServices(
			app.Spec.ForProvider.Services, toAdd, cmd.DeleteService, cmd.Writer,
		)
	}
}

func triggerTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (h healthProbe) ToProbePatch() application.ProbePatch {
	var pp application.ProbePatch

	if h.Path != nil {
		if p := strings.TrimSpace(*h.Path); p == "" {
			pp.Path = application.OptString{State: application.Clear}
		} else {
			pp.Path = application.OptString{State: application.Set, Val: p}
		}
	}
	if h.PeriodSeconds != nil {
		if ps := *h.PeriodSeconds; ps <= 0 {
			pp.PeriodSeconds = application.OptInt32{State: application.Clear}
		} else {
			pp.PeriodSeconds = application.OptInt32{State: application.Set, Val: ps}
		}
	}
	return pp
}

func (h healthProbe) applyUpdates(cfg *apps.Config) {
	application.ApplyProbePatch(cfg, h.ToProbePatch())
}

func (job deployJob) applyUpdates(cfg *apps.Config) {
	if job.Enabled != nil && !*job.Enabled {
		// if enabled is explicitly set to false we set the DeployJob field to
		// nil on the API, to completely remove the object.
		cfg.DeployJob = nil
		return
	}

	if job.Name != nil && len(*job.Name) != 0 {
		ensureDeployJob(cfg).DeployJob.Name = *job.Name
	}
	if job.Command != nil && len(*job.Command) != 0 {
		ensureDeployJob(cfg).DeployJob.Command = *job.Command
	}
	if job.Retries != nil {
		ensureDeployJob(cfg).DeployJob.Retries = job.Retries
	}
	if job.Timeout != nil {
		ensureDeployJob(cfg).DeployJob.Timeout = &metav1.Duration{Duration: *job.Timeout}
	}
}

func ensureDeployJob(cfg *apps.Config) *apps.Config {
	if cfg.DeployJob == nil {
		cfg.DeployJob = &apps.DeployJob{}
	}
	return cfg
}

func (job workerJob) applyUpdates(w format.Writer, cfg *apps.Config) {
	if job.Name == nil {
		w.Warningf("you need to pass a job name to update the command or size")
		return
	}
	for i := range cfg.WorkerJobs {
		if cfg.WorkerJobs[i].Name == *job.Name {
			if job.Command != nil {
				cfg.WorkerJobs[i].Command = *job.Command
			}
			if job.Size != nil {
				cfg.WorkerJobs[i].Size = new(apps.ApplicationSize(*job.Size))
			}
			return
		}
	}

	newJob := apps.WorkerJob{Name: *job.Name}
	if job.Command != nil {
		newJob.Command = *job.Command
	}
	if job.Size != nil {
		newJob.Size = new(apps.ApplicationSize(*job.Size))
	}
	cfg.WorkerJobs = append(cfg.WorkerJobs, newJob)
}

func deleteWorkerJob(w format.Writer, name string, cfg *apps.Config) {
	newJobs := []apps.WorkerJob{}
	for _, wj := range cfg.WorkerJobs {
		if wj.Name != name {
			newJobs = append(newJobs, wj)
		}
	}
	if len(cfg.WorkerJobs) == len(newJobs) {
		w.Warningf("did not find a worker job with the name %q", name)
		return
	}
	cfg.WorkerJobs = newJobs
}

func (job scheduledJob) applyUpdates(w format.Writer, cfg *apps.Config) {
	if job.Name == nil {
		w.Warningf("you need to pass a job name to update the command, schedule or size")
		return
	}

	for i := range cfg.ScheduledJobs {
		if cfg.ScheduledJobs[i].Name == *job.Name {
			if job.Command != nil {
				cfg.ScheduledJobs[i].Command = *job.Command
			}
			if job.Size != nil {
				cfg.ScheduledJobs[i].Size = new(apps.ApplicationSize(*job.Size))
			}
			if job.Schedule != nil {
				cfg.ScheduledJobs[i].Schedule = *job.Schedule
			}
			if job.TimeZone != nil {
				cfg.ScheduledJobs[i].TimeZone = *job.TimeZone
			}
			if job.Retries != nil {
				cfg.ScheduledJobs[i].Retries = job.Retries
			}
			if job.Timeout != nil {
				cfg.ScheduledJobs[i].Timeout = &metav1.Duration{Duration: *job.Timeout}
			}
			return
		}
	}

	newJob := apps.ScheduledJob{Name: *job.Name}
	if job.Command != nil {
		newJob.Command = *job.Command
	}
	if job.Size != nil {
		newJob.Size = new(apps.ApplicationSize(*job.Size))
	}
	if job.TimeZone != nil {
		newJob.TimeZone = *job.TimeZone
	}
	if job.Schedule != nil {
		newJob.Schedule = *job.Schedule
	}
	if job.Retries != nil {
		newJob.Retries = job.Retries
	}
	if job.Timeout != nil {
		newJob.Timeout = &metav1.Duration{Duration: *job.Timeout}
	}
	cfg.ScheduledJobs = append(cfg.ScheduledJobs, newJob)
}

func deleteScheduledJob(w format.Writer, name string, cfg *apps.Config) {
	newJobs := []apps.ScheduledJob{}
	for _, sj := range cfg.ScheduledJobs {
		if sj.Name != name {
			newJobs = append(newJobs, sj)
		}
	}
	if len(cfg.ScheduledJobs) == len(newJobs) {
		w.Warningf("did not find a scheduled job with the name %q", name)
		return
	}
	cfg.ScheduledJobs = newJobs
}

// buildType returns the build type of --build-type or of the deprecated
// --buildpack-stack flag. These are mutually exclusive.
func (cmd *applicationCmd) buildType() string {
	if cmd.BuildType != nil {
		return *cmd.BuildType
	}
	if cmd.BuildpackStack != nil {
		return *cmd.BuildpackStack
	}
	return ""
}

func warnIfDockerfileNotEnabled(w format.Writer, app *apps.Application, flag string) {
	if !app.Spec.ForProvider.DockerfileBuild.Enabled {
		w.Warningf("updating %s has no effect as dockerfile builds are not enabled on this app", flag)
	}
}

func gitAuthFromApp(ctx context.Context, client *api.Client, app *apps.Application) (gitinfo.Auth, error) {
	secret := gitinfo.NewAuthSecret(app)
	if err := client.Get(ctx, client.Name(secret.Name), secret); err != nil {
		return gitinfo.Auth{}, err
	}
	var auth gitinfo.Auth
	auth.UpdateFromSecret(secret)

	return auth, nil
}
