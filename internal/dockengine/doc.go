// Package dockengine runs the commands behind the dock's and the rail's
// custom components on their refresh rules, and sends each new value to the
// model as an Update. It also cleans a command's output for the cell: it
// strips control sequences and cuts the text to the cell's width.
package dockengine
