package project

import (
	"fmt"
	"sort"

	"infinite-canvas/backend/internal/model"
	localtask "infinite-canvas/backend/internal/task"
)

// 原结果保留输出槽位，已持久化的交付记录提供权威资源，所有制作登记共用此读取。
func (s *Service) productionTaskOutputs(task model.Task) ([]localtask.CanonicalOutput, error) {
	rows, err := s.repo.GenerationOutputResults(task.ID)
	if err != nil {
		return nil, err
	}
	stored, err := localtask.DecodeOutputResults(rows)
	if err != nil {
		return nil, err
	}
	byIndex := make(map[int]localtask.CanonicalOutput)
	for _, output := range localtask.CanonicalOutputs(task.ResultJSON, task.Type) {
		byIndex[output.OutputIndex] = output
	}
	for _, output := range stored {
		if previous, ok := byIndex[output.OutputIndex]; ok && previous.MediaType != "" && output.MediaType != previous.MediaType {
			return nil, fmt.Errorf("原任务第 %d 项交付媒体类型不一致", output.OutputIndex+1)
		}
		byIndex[output.OutputIndex] = output
	}
	outputs := make([]localtask.CanonicalOutput, 0, len(byIndex))
	for _, output := range byIndex {
		outputs = append(outputs, output)
	}
	sort.Slice(outputs, func(i, j int) bool { return outputs[i].OutputIndex < outputs[j].OutputIndex })
	return outputs, nil
}
