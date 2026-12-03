package testutil

import (
	runtimev1 "github.com/crossplane/crossplane-runtime/apis/common/v1"
	meta "github.com/ninech/apis/meta/v1alpha1"
	storage "github.com/ninech/apis/storage/v1alpha1"
)

func KeyValueStore(name, project string, location meta.LocationName) *storage.KeyValueStore {
	return &storage.KeyValueStore{
		Name:      name,
		Namespace: project,
		Spec: storage.KeyValueStoreSpec{
			ResourceSpec: runtimev1.ResourceSpec{
				WriteConnectionSecretToReference: &runtimev1.SecretReference{
					Name:      name,
					Namespace: project,
				},
			},
			ForProvider: storage.KeyValueStoreParameters{
				Location: location,
			},
		},
	}
}
