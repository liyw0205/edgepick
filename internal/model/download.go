package model

type DownloadMeasurement struct {
	State      string  `json:"state"`
	Category   string  `json:"category,omitempty"`
	HTTPStatus int     `json:"httpStatus,omitempty"`
	Bytes      int64   `json:"bytes"`
	ElapsedMs  float64 `json:"elapsedMs"`
	MiBps      float64 `json:"mibps"`
	StopReason string  `json:"stopReason,omitempty"`
}

type DownloadItem struct {
	Endpoint string `json:"endpoint"`
	DownloadMeasurement
}

type DownloadReport struct {
	Eligible   int                 `json:"eligible"`
	Selected   int                 `json:"selected"`
	Passed     int                 `json:"passed"`
	Failed     int                 `json:"failed"`
	NotTested  int                 `json:"notTested"`
	Cancelled  int                 `json:"cancelled"`
	Bytes      int64               `json:"bytes"`
	ElapsedMs  float64             `json:"elapsedMs"`
	StopReason string              `json:"stopReason,omitempty"`
	Preflight  DownloadMeasurement `json:"preflight"`
	Items      []DownloadItem      `json:"items"`
}

func (r *DownloadReport) Clone() *DownloadReport {
	if r == nil {
		return nil
	}
	out := *r
	out.Items = append([]DownloadItem{}, r.Items...)
	return &out
}
