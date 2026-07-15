// Package domain holds the Icons8 entity types and the pure business rules that
// operate on them.
//
// Layer role: domain (innermost). It performs no I/O and imports no other
// project package — only pure-computation standard-library packages. Every other
// layer may depend on domain; domain depends on nothing. This is what keeps the
// entity types and rules trivially testable and free of import cycles.
package domain
