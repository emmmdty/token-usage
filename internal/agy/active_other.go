//go:build !windows

package agy

func defaultActiveCredStores() (CredentialStore, CredentialStore) {
	return nil, nil
}

func defaultActiveCredStore() CredentialStore {
	active, _ := defaultActiveCredStores()
	return active
}
