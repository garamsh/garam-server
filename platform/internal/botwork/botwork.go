// Package botwork holds what is left of the names the bots of a
// person's PC gave their works. Nothing writes or reads one (ADR-0472):
// bot_work_names and bot_work_pcs stay for one release, their rows are
// sealed again as a key changes and go with what they belong to.
package botwork

// ColumnName is what a sealed name is bound to.
const ColumnName = "bot_work_names.name"
