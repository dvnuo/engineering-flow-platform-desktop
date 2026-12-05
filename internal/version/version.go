// Package version is the one place that says which version of EFP Desktop
// this source is. The app shows it and sends it to the EFP Portal, and the
// release tool states it (tools/release), so the two cannot disagree.
//
// wails.json says the same in info.productVersion, which is what Windows
// shows for the executable; a test keeps the two together.
package version

// Number is two to four numbers with dots. A release is taken by installed
// apps only when its number is greater than theirs.
const Number = "0.11.0"
