package api

// RecordedOperations is each recorded route with its operationId.
func RecordedOperations() map[string]string {
	ids := map[string]string{}
	for pattern, op := range recordedOperations {
		ids[pattern] = op.id
	}
	return ids
}
