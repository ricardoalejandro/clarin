package database

import _ "embed"

// A single PostgreSQL statement keeps the split and its completion flag atomic.
//go:embed private_line_history.sql
var privateLineHistorySQL string
