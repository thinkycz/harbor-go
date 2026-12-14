package actions

import (
	"app/models"
	"testing"
)

func TestChartSamplesDoNotExtendObservation(t *testing.T) {
	old := []models.Resource{{"name": "Monitor", "history": "[[1,2,3,4],[3000000,1,2,3],[3000300,1,1,1]]", "healthyHours": "300"}}
	series := []models.Resource{{"name": "Monitor", "history": "[[3000300,2,2,2],[3000600,3,3,3]]", "healthyHours": "0"}}
	retainSamples(old, series)
	if series[0]["history"] != "[[3000000,1,2,3],[3000300,2,2,2],[3000600,3,3,3]]" || series[0]["healthyHours"] != "0" {
		t.Fatal(series)
	}
}
