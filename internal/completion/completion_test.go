package completion

import (
	"bytes"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"github.com/alecthomas/kong"
	kongcompletion "github.com/jotaen/kong-completion"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestCommandBindsResourceNames(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	parser, err := kong.New(&bindGrammar{})
	is.NoError(err)

	cmd, err := Command(t.Context(), parser, &testutil.Credentials{}, slog.New(slog.DiscardHandler))
	is.NoError(err)

	tests := map[string]string{
		"postgres": "postgres",
		"pg":       "postgres",
		"clusters": "kubernetesclusters",
		"vcluster": "kubernetesclusters",
	}

	for command, want := range tests {
		predictors, ok := cmd.Sub["get"].Sub[command].Args.(*kongcompletion.PositionalPredictor)
		is.True(ok, "get %s completes no positional argument", command)

		bound, ok := predictors.Predictors[0].(*resourcePredictor)
		is.True(ok, "get %s completes no resource name", command)
		is.Equal(want, bound.resource)
	}
}

func TestRegisterWithoutRequiredFlags(t *testing.T) {
	t.Parallel()

	var grammar struct {
		Project string `short:"p"`
	}

	parser, err := kong.New(&grammar)
	require.NoError(t, err)
	require.ErrorContains(t, Register(t.Context(), parser, &testutil.Credentials{}, slog.New(slog.DiscardHandler)), apiClusterFlag)
}

func TestRegisterCompletes(t *testing.T) {
	is := require.New(t)

	const compLine = "nctl get "

	var grammar struct {
		APICluster string `name:"api-cluster"`
		Project    string `short:"p"`
		Get        struct {
			Postgres struct{} `cmd:""`
		} `cmd:""`
	}

	out := &bytes.Buffer{}
	exited := -1

	parser, err := kong.New(&grammar, kong.Name("nctl"), kong.Writers(out, out),
		kong.Exit(func(code int) { exited = code }))
	is.NoError(err)

	t.Setenv("COMP_LINE", compLine)
	t.Setenv("COMP_POINT", strconv.Itoa(len(compLine)))

	is.NoError(Register(t.Context(), parser, &testutil.Credentials{}, NewDebugLogger(t.Output())))
	is.Equal(0, exited, "completion did not exit the CLI")
	is.Equal([]string{"postgres"}, strings.Fields(out.String()))
}

func TestRegisterCompletesInheritedFlagsOnce(t *testing.T) {
	is := require.New(t)

	const compLine = "nctl get postgres --sel"

	var grammar struct {
		APICluster string `name:"api-cluster"`
		Project    string `short:"p"`
		Get        struct {
			Selector string   `completion-predictor:"client:label_selector"`
			Postgres struct{} `cmd:""`
		} `cmd:""`
	}

	out := &bytes.Buffer{}

	parser, err := kong.New(&grammar, kong.Name("nctl"), kong.Writers(out, out),
		kong.Exit(func(int) {}))
	is.NoError(err)

	t.Setenv("COMP_LINE", compLine)
	t.Setenv("COMP_POINT", strconv.Itoa(len(compLine)))

	is.NoError(Register(t.Context(), parser, &testutil.Credentials{}, NewDebugLogger(t.Output())))
	is.Equal([]string{"--selector"}, strings.Fields(out.String()))
}

func TestRegisterWithoutCompletionLine(t *testing.T) {
	is := require.New(t)

	var grammar struct {
		APICluster string `name:"api-cluster"`
		Project    string `short:"p"`
		Get        struct {
			Postgres struct{} `cmd:""`
		} `cmd:""`
	}

	exited := -1

	parser, err := kong.New(&grammar, kong.Name("nctl"),
		kong.Exit(func(code int) { exited = code }))
	is.NoError(err)

	t.Setenv("COMP_LINE", "")

	is.NoError(Register(t.Context(), parser, &testutil.Credentials{}, slog.New(slog.DiscardHandler)))
	is.Equal(-1, exited, "completion exited the CLI")
}
