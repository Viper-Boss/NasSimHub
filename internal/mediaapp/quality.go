// SPDX-License-Identifier: AGPL-3.0-only
package mediaapp

import "github.com/human-agent65535/modemdeck/internal/callmedia"

func (s *Service) PCMQuality(callID string) (callmedia.PCMQuality, bool) {
	source, ok := s.core.(interface {
		PCMQuality(string) (callmedia.PCMQuality, bool)
	})
	if !ok {
		return callmedia.PCMQuality{}, false
	}
	return source.PCMQuality(callID)
}
