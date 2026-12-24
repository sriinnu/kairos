//go:build !darwin && !windows

package config

import "fmt"

func readStoreKey(provider AIProvider) (string, error) {
	return "", fmt.Errorf("Kairos native credential store is not supported on this OS")
}
