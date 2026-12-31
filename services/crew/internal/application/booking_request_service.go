package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

type CreateBookingRequest struct {
	AssignmentID uuid.UUID `json:"assignment_id"`
	ProjectName  string    `json:"project_name"`
	Location     string    `json:"location,omitempty"`
	Message      string    `json:"message,omitempty"`
}

type CreateBookingResult struct {
	*domain.CrewBookingRequest
	ResponseToken string `json:"response_token"`
}

type BookingDetails struct {
	ProjectName    string `json:"project_name"`
	ProjectDates   string `json:"project_dates"`
	Role           string `json:"role"`
	Location       string `json:"location,omitempty"`
	Message        string `json:"message,omitempty"`
	FreelancerName string `json:"freelancer_name"`
	Status         string `json:"status"`
}

type RespondBookingRequest struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

type BookingRequestService struct {
	repository     domain.BookingRequestRepository
	assignmentRepo domain.AssignmentRepository
	memberRepo     domain.CrewMemberRepository
	now            func() time.Time
	logger         zerolog.Logger
}

func NewBookingRequestService(repository domain.BookingRequestRepository, assignmentRepo domain.AssignmentRepository, memberRepo domain.CrewMemberRepository, logger zerolog.Logger) *BookingRequestService {
	return &BookingRequestService{repository: repository, assignmentRepo: assignmentRepo, memberRepo: memberRepo, now: time.Now, logger: logger.With().Str("service", "booking_request").Logger()}
}

func bookingToken() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("generate booking token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	return token, hash[:], nil
}

func hashBookingToken(token string) ([]byte, error) {
	if len(token) != 43 || strings.ContainsAny(token, "/+=") {
		return nil, domain.ErrBookingRequestNotFound
	}
	if _, err := base64.RawURLEncoding.DecodeString(token); err != nil {
		return nil, domain.ErrBookingRequestNotFound
	}
	hash := sha256.Sum256([]byte(token))
	return hash[:], nil
}

func validateBookingText(value string, max int) bool {
	return utf8.ValidString(value) && utf8.RuneCountInString(value) <= max && !strings.ContainsRune(value, '\x00')
}

func (s *BookingRequestService) Create(ctx context.Context, tenantID uuid.UUID, req CreateBookingRequest) (*CreateBookingResult, error) {
	req.ProjectName = strings.TrimSpace(req.ProjectName)
	req.Location = strings.TrimSpace(req.Location)
	req.Message = strings.TrimSpace(req.Message)
	if req.AssignmentID == uuid.Nil || req.ProjectName == "" || !validateBookingText(req.ProjectName, 255) || !validateBookingText(req.Location, 500) || !validateBookingText(req.Message, 2000) {
		return nil, domain.ErrInvalidBookingRequest
	}
	assignment, err := s.assignmentRepo.GetByID(ctx, req.AssignmentID, tenantID)
	if err != nil {
		return nil, err
	}
	if assignment.Status == domain.AssignmentStatusCancelled || assignment.Status == domain.AssignmentStatusCompleted {
		return nil, domain.ErrInvalidBookingRequest
	}
	member, err := s.memberRepo.GetByID(ctx, assignment.CrewMemberID, tenantID)
	if err != nil {
		return nil, err
	}
	if !member.IsActive {
		return nil, domain.ErrCrewMemberInactive
	}
	address, err := mail.ParseAddress(strings.TrimSpace(member.Email))
	if err != nil || !strings.EqualFold(address.Address, strings.TrimSpace(member.Email)) {
		return nil, domain.ErrBookingEmailRequired
	}
	token, tokenHash, err := bookingToken()
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	request := &domain.CrewBookingRequest{
		ID: uuid.New(), AssignmentID: assignment.ID, CrewMemberID: member.ID,
		ProjectID: assignment.ProjectID, TenantID: tenantID,
		CrewMemberName:  strings.TrimSpace(member.FirstName + " " + member.LastName),
		CrewMemberEmail: address.Address, ProjectName: req.ProjectName,
		StartDate: assignment.StartDate, EndDate: assignment.EndDate, Role: assignment.Role,
		Location: req.Location, Message: req.Message, Status: domain.BookingStatusPending,
		CreatedAt: now, ExpiresAt: now.Add(30 * 24 * time.Hour),
	}
	if err := s.repository.Create(ctx, request, tokenHash); err != nil {
		return nil, err
	}
	s.logger.Info().Str("booking_request_id", request.ID.String()).Str("assignment_id", assignment.ID.String()).Str("tenant_id", tenantID.String()).Msg("booking request created")
	return &CreateBookingResult{CrewBookingRequest: request, ResponseToken: token}, nil
}

func (s *BookingRequestService) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.CrewBookingRequest, error) {
	requests, err := s.repository.List(ctx, tenantID)
	for _, request := range requests {
		if request.Status == domain.BookingStatusPending && !s.now().Before(request.ExpiresAt) {
			request.Status = domain.BookingStatusExpired
		}
	}
	return requests, err
}

func (s *BookingRequestService) Details(ctx context.Context, token string) (*BookingDetails, error) {
	hash, err := hashBookingToken(token)
	if err != nil {
		return nil, err
	}
	request, err := s.repository.GetByTokenHash(ctx, hash)
	if err != nil {
		return nil, err
	}
	if request.Status == domain.BookingStatusExpired || request.Status == domain.BookingStatusPending && !s.now().Before(request.ExpiresAt) {
		return nil, domain.ErrBookingRequestExpired
	}
	dates := request.StartDate
	if request.EndDate != "" && request.EndDate != request.StartDate {
		dates += " – " + request.EndDate
	}
	return &BookingDetails{ProjectName: request.ProjectName, ProjectDates: dates, Role: request.Role, Location: request.Location, Message: request.Message, FreelancerName: request.CrewMemberName, Status: request.Status}, nil
}

func (s *BookingRequestService) Respond(ctx context.Context, token string, req RespondBookingRequest) (*domain.CrewBookingRequest, error) {
	hash, err := hashBookingToken(token)
	if err != nil {
		return nil, err
	}
	req.Status = strings.TrimSpace(req.Status)
	req.Message = strings.TrimSpace(req.Message)
	if req.Status != domain.BookingStatusAccepted && req.Status != domain.BookingStatusDeclined && req.Status != domain.BookingStatusAlternative {
		return nil, domain.ErrInvalidBookingResponse
	}
	if !validateBookingText(req.Message, 2000) || req.Status == domain.BookingStatusAlternative && req.Message == "" {
		return nil, domain.ErrInvalidBookingResponse
	}
	request, err := s.repository.Respond(ctx, hash, req.Status, req.Message, s.now().UTC())
	return request, err
}
