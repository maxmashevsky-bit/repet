package httpapi

import "tutor-platform/services/core/internal/domain"

func fixtureCatalogRevision(revision int) catalogRevisionInput {
	return catalogRevisionInput{ExpectedRevision: &revision}
}

func fixtureLessonEdit(input domain.LearningLessonInput, revision int) any {
	return struct {
		domain.LearningLessonInput
		catalogRevisionInput
	}{input, fixtureCatalogRevision(revision)}
}

func fixtureExerciseWrite(input domain.ExerciseInput, revision int, nonce string) any {
	return struct {
		domain.ExerciseInput
		catalogRevisionInput
		RequestNonce string `json:"request_nonce,omitempty"`
	}{input, fixtureCatalogRevision(revision), nonce}
}
