package api

// RecordedOperations is each recorded route with its operationId.
func RecordedOperations() map[string]string {
	ids := map[string]string{}
	for pattern, op := range recordedOperations {
		ids[pattern] = op.id
	}
	return ids
}

// RecordedTables is each recorded route with the tables whose rows are
// its lines.
func RecordedTables() map[string][]string {
	tables := map[string][]string{}
	for pattern, op := range recordedOperations {
		tables[pattern] = op.tables
	}
	return tables
}
