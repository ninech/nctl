package get

import (
	"bytes"
	"testing"

	apps "github.com/ninech/apis/apps/v1alpha1"
	"github.com/ninech/nctl/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestBuild(t *testing.T) {
	t.Parallel()
	is := require.New(t)

	build := apps.Build{
		Kind:       apps.BuildKind,
		APIVersion: apps.BuildGroupVersionKind.Version,
		Name:       "test",
		Namespace:  testutil.DefaultProject,
		Spec:       apps.BuildSpec{},
	}
	build2 := build
	build2.Name = build2.Name + "-2"

	buf := &bytes.Buffer{}
	get := NewTestCmd(t, buf, full)

	apiClient := testutil.SetupClient(t,
		testutil.WithNameIndexFor(&apps.Build{}),
		testutil.WithObjects(&build, &build2),
	)

	cmd := buildCmd{}
	if err := cmd.Run(t.Context(), apiClient, get); err != nil {
		t.Fatal(err)
	}

	is.Equal(3, testutil.CountLines(buf.String()))
	buf.Reset()

	cmd.Name = build.Name
	if err := cmd.Run(t.Context(), apiClient, get); err != nil {
		t.Fatal(err)
	}

	is.Equal(2, testutil.CountLines(buf.String()))
	buf.Reset()

	get.Format = noHeader
	if err := cmd.Run(t.Context(), apiClient, get); err != nil {
		t.Fatal(err)
	}

	is.Equal(1, testutil.CountLines(buf.String()))
}
