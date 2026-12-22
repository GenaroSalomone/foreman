//go:build !hw_lifecycle_fixture

package lifecycle

// Production dispatch has no mixed-writer cutover contract yet.
const offlineProvisioning = false
