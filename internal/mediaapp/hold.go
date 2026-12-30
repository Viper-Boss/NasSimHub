// SPDX-License-Identifier: AGPL-3.0-only
package mediaapp

import "github.com/human-agent65535/modemdeck/internal/callmedia"

func (s *Service) WebSource(id string) string {
	core, ok := s.core.(*callmedia.Core)
	if !ok {
		return ""
	}
	return core.WebSource(id)
}

func (s *Service) MoveToPCM(id, source, target string, transfer func(func() error) error) (*callmedia.PCMLink, error) {
	core, ok := s.core.(*callmedia.Core)
	if !ok {
		return nil, ErrUnavailable
	}
	return core.MoveToPCM(id, source, target, transfer)
}

func (s *Service) SetLocalHold(id string, hold bool, transition func(func() error) error) error {
	core, ok := s.core.(*callmedia.Core)
	if !ok {
		return ErrUnavailable
	}
	return core.SetLocalHold(id, hold, transition)
}
