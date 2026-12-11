// Package log provides gh-ost's legacy logger types without process-wide output
// or exit calls. Yearning supplies a per-migration base.Logger.
package log

import (
	"errors"
	"fmt"
)

type LogLevel int

const (
	FATAL LogLevel = iota
	CRITICAL
	ERROR
	WARNING
	NOTICE
	INFO
	DEBUG
)

func Debug(string, ...interface{}) string       { return "" }
func Debugf(string, ...interface{}) string      { return "" }
func Info(string, ...interface{}) string        { return "" }
func Infof(string, ...interface{}) string       { return "" }
func Warning(f string, a ...interface{}) error  { return fmt.Errorf(f, a...) }
func Warningf(f string, a ...interface{}) error { return fmt.Errorf(f, a...) }
func Error(f string, a ...interface{}) error    { return fmt.Errorf(f, a...) }
func Errorf(f string, a ...interface{}) error   { return fmt.Errorf(f, a...) }
func Errore(err error) error                    { return err }
func Fatal(string, ...interface{}) error        { return errors.New("gh-ost fatal error") }
func Fatalf(string, ...interface{}) error       { return errors.New("gh-ost fatal error") }
func Fatale(err error) error                    { return err }
func SetLevel(LogLevel)                         {}
func SetPrintStackTrace(bool)                   {}
