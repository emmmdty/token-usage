//go:build !windows

package agy

func defaultActiveCredStore() CredentialStore {
	return nil
}
