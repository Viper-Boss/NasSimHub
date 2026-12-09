//go:build !linux

package rustsimusb

import "errors"

func ports() ([]string, error) { return nil, nil }

func openPort(string) (port, error) { return nil, errors.New("USB binding requires a Linux host") }
