package reference

import (
	appreference "github.com/proshop-app/proshop-marketplace/internal/application/reference"
)

type brandCandidateRequest struct {
	Items []appreference.CandidateRequest `json:"items"`
}

type brandCandidateResponse struct {
	Items []appreference.CandidateResult `json:"items"`
}
