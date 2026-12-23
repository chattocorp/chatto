//go:build !bootstrap && !test_endpoints

package connectapi

// Production builds do not mount synthetic data generation.
// DevelopmentSeedProcedure disables the development-only grant in release builds.
const DevelopmentSeedProcedure = ""

func (a *API) developmentHandlers() []Handler { return nil }
