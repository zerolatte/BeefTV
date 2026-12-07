package task

import "infinite-canvas/backend/internal/model"

// Summary 复用既有权威任务投影，供批次详情读取单个任务而不公开原始请求。
func (s *Service) Summary(userID, id string) (Summary, error) {
	if s.store == nil || s.deps.Present == nil {
		return Summary{}, unavailable()
	}
	row, err := s.store.TaskForUser(userID, id)
	if err != nil {
		return Summary{}, err
	}
	s.hydrateProviderRequestID(row)
	values := s.deps.Present.Summaries([]model.Task{*row})
	if len(values) != 1 {
		return Summary{}, unavailable()
	}
	return values[0], nil
}
