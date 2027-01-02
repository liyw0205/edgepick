package subscription

import "github.com/liyw0205/edgepick/internal/model"

func (m *Manager) updateProgress(report *model.PublicationDiagnostics) {
	m.progressMu.Lock()
	defer m.progressMu.Unlock()
	if m.progressReport == report {
		m.progressSnapshot = report.Clone()
	}
}

func (m *Manager) Progress(id string) (bool, *model.PublicationDiagnostics) {
	m.progressMu.Lock()
	defer m.progressMu.Unlock()
	if m.progressID != id || m.progressSnapshot == nil {
		return false, nil
	}
	return true, m.progressSnapshot.Clone()
}

func (m *Manager) Cancel(id string) bool {
	m.progressMu.Lock()
	defer m.progressMu.Unlock()
	if m.progressID != id || m.progressCancel == nil {
		return false
	}
	m.progressCancel()
	return true
}
