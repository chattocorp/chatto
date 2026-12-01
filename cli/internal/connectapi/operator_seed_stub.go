//go:build !bootstrap && !test_endpoints

package connectapi

// Production builds do not mount synthetic data generation.
func (a *API) operatorSeedHandlers() []Handler { return nil }
