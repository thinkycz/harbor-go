package actions

import (
	"app/models"
	"encoding/json"
	"slices"
)

func monitorRow(items []models.Resource) models.Resource {
	for _, item := range items {
		if item["name"] == "Monitor" {
			return item
		}
	}
	return nil
}

// Chart history is local and may have gaps. Only the server can prove continuity.
func retainSamples(old, current []models.Resource) {
	row := monitorRow(current)
	if row == nil {
		return
	}
	var recent, previous [][]float64
	if json.Unmarshal([]byte(row["history"]), &recent) != nil || len(recent) == 0 || len(recent[len(recent)-1]) < 4 {
		return
	}
	end := int64(recent[len(recent)-1][0])
	_ = json.Unmarshal([]byte(monitorRow(old)["history"]), &previous)
	byTime := map[int64][]float64{}
	for _, rows := range [][][]float64{previous, recent} {
		for _, r := range rows {
			if len(r) != 4 && len(r) != 6 {
				continue
			}
			at := int64(r[0])
			if at <= end && at >= end-30*86400 {
				byTime[at] = r
			}
		}
	}
	timestamps := make([]int64, 0, len(byTime))
	for t := range byTime {
		timestamps = append(timestamps, t)
	}
	slices.Sort(timestamps)
	merged := make([][]float64, 0, len(timestamps))
	for _, t := range timestamps[max(0, len(timestamps)-9000):] {
		merged = append(merged, byTime[t])
	}
	data, err := json.Marshal(merged)
	if err == nil {
		row["history"] = string(data)
	}
}
