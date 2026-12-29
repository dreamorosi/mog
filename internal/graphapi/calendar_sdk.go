package graphapi

import (
	"fmt"
	"strings"
	"time"

	"github.com/microsoft/kiota-abstractions-go/serialization"
	"github.com/microsoftgraph/msgraph-sdk-go/models"
)

// The SDK-typed calendar helpers below remain only for delta.go (convertEvent)
// and todo.go (buildRecurrence, formatRecurrence) until those move to the
// plain HTTP client. calendarEventFromWire and calendarRecurrenceInput are
// their replacements.

func convertEvent(e models.Eventable) CalendarEvent {
	ev := CalendarEvent{}
	ev.OriginalStartTimeZone = derefStr(e.GetOriginalStartTimeZone())
	ev.OriginalEndTimeZone = derefStr(e.GetOriginalEndTimeZone())
	if e.GetId() != nil {
		ev.ID = *e.GetId()
	}
	if e.GetSubject() != nil {
		ev.Subject = *e.GetSubject()
	}
	if e.GetStart() != nil && e.GetStart().GetDateTime() != nil {
		ev.Start = normalizeGraphUTC(*e.GetStart().GetDateTime())
		ev.StartTimeZone = derefStr(e.GetStart().GetTimeZone())
	}
	if e.GetEnd() != nil && e.GetEnd().GetDateTime() != nil {
		ev.End = normalizeGraphUTC(*e.GetEnd().GetDateTime())
		ev.EndTimeZone = derefStr(e.GetEnd().GetTimeZone())
	}
	if e.GetLocation() != nil && e.GetLocation().GetDisplayName() != nil {
		ev.Location = *e.GetLocation().GetDisplayName()
	}
	if e.GetOrganizer() != nil && e.GetOrganizer().GetEmailAddress() != nil && e.GetOrganizer().GetEmailAddress().GetAddress() != nil {
		ev.Organizer = *e.GetOrganizer().GetEmailAddress().GetAddress()
	}
	if e.GetAttendees() != nil {
		for _, a := range e.GetAttendees() {
			if a.GetEmailAddress() != nil && a.GetEmailAddress().GetAddress() != nil {
				ev.Attendees = append(ev.Attendees, *a.GetEmailAddress().GetAddress())
			}
			d := AttendeeDetails{}
			if a.GetEmailAddress() != nil {
				d.Name = derefStr(a.GetEmailAddress().GetName())
				d.Address = derefStr(a.GetEmailAddress().GetAddress())
			}
			if a.GetTypeEscaped() != nil {
				d.Type = a.GetTypeEscaped().String()
			}
			if a.GetStatus() != nil {
				if a.GetStatus().GetResponse() != nil {
					d.Response = a.GetStatus().GetResponse().String()
				}
				if a.GetStatus().GetTime() != nil {
					d.ResponseTime = a.GetStatus().GetTime().Format(time.RFC3339)
				}
			}
			ev.AttendeeDetails = append(ev.AttendeeDetails, d)
		}
	}
	if s := e.GetResponseStatus(); s != nil {
		ev.ResponseStatus = &EventResponseStatus{}
		if s.GetResponse() != nil {
			ev.ResponseStatus.Response = s.GetResponse().String()
		}
		if s.GetTime() != nil {
			ev.ResponseStatus.Time = s.GetTime().Format(time.RFC3339)
		}
	}
	if e.GetIsAllDay() != nil {
		ev.IsAllDay = *e.GetIsAllDay()
	}
	if e.GetIsOnlineMeeting() != nil {
		ev.IsOnline = *e.GetIsOnlineMeeting()
	}
	if e.GetOnlineMeetingUrl() != nil {
		ev.OnlineURL = *e.GetOnlineMeetingUrl()
	}
	if e.GetShowAs() != nil {
		ev.Status = e.GetShowAs().String()
	}
	if e.GetBodyPreview() != nil {
		ev.BodyPreview = *e.GetBodyPreview()
	}
	if e.GetBody() != nil {
		if e.GetBody().GetContent() != nil {
			ev.Body = *e.GetBody().GetContent()
		}
		if e.GetBody().GetContentType() != nil {
			ev.BodyType = e.GetBody().GetContentType().String()
		}
	}
	if e.GetICalUId() != nil {
		ev.ICalUID = *e.GetICalUId()
	}
	if e.GetChangeKey() != nil {
		ev.ChangeKey = *e.GetChangeKey()
	}
	if e.GetCreatedDateTime() != nil {
		ev.CreatedAt = e.GetCreatedDateTime().Format(time.RFC3339)
	}
	if e.GetLastModifiedDateTime() != nil {
		ev.ModifiedAt = e.GetLastModifiedDateTime().Format(time.RFC3339)
	}
	if e.GetTypeEscaped() != nil {
		ev.EventType = e.GetTypeEscaped().String()
	}
	if e.GetSeriesMasterId() != nil {
		ev.SeriesMasterID = *e.GetSeriesMasterId()
	}
	if e.GetOriginalStart() != nil {
		ev.OriginalStart = e.GetOriginalStart().Format(time.RFC3339)
	}
	if e.GetIsCancelled() != nil {
		ev.IsCancelled = *e.GetIsCancelled()
	}
	if e.GetIsReminderOn() != nil {
		v := *e.GetIsReminderOn()
		ev.IsReminderOn = &v
	}
	if e.GetReminderMinutesBeforeStart() != nil {
		v := *e.GetReminderMinutesBeforeStart()
		ev.ReminderMinutes = &v
	}
	if e.GetTransactionId() != nil {
		ev.TransactionID = *e.GetTransactionId()
	}
	if e.GetRecurrence() != nil {
		ev.Recurrence = formatRecurrence(e.GetRecurrence())
		ev.RecurrenceDetails = convertRecurrenceDetails(e.GetRecurrence())
	}
	return ev
}

func convertRecurrenceDetails(r models.PatternedRecurrenceable) *RecurrenceDetails {
	d := &RecurrenceDetails{}
	if p := r.GetPattern(); p != nil {
		if p.GetTypeEscaped() != nil {
			d.PatternType = p.GetTypeEscaped().String()
		}
		if p.GetInterval() != nil {
			d.Interval = *p.GetInterval()
		}
		for _, day := range p.GetDaysOfWeek() {
			d.DaysOfWeek = append(d.DaysOfWeek, day.String())
		}
		if p.GetDayOfMonth() != nil {
			d.DayOfMonth = *p.GetDayOfMonth()
		}
		if p.GetMonth() != nil {
			d.Month = *p.GetMonth()
		}
		if p.GetIndex() != nil {
			d.Index = p.GetIndex().String()
		}
	}
	if rr := r.GetRangeEscaped(); rr != nil {
		if rr.GetTypeEscaped() != nil {
			d.RangeType = rr.GetTypeEscaped().String()
		}
		if rr.GetStartDate() != nil {
			d.StartDate = rr.GetStartDate().String()
		}
		if rr.GetEndDate() != nil {
			d.EndDate = rr.GetEndDate().String()
		}
		if rr.GetNumberOfOccurrences() != nil {
			d.NumberOfOccurrences = *rr.GetNumberOfOccurrences()
		}
	}
	return d
}

// buildRecurrence creates a PatternedRecurrence from a simple recurrence string.
func buildRecurrence(recurrence string, start time.Time) (models.PatternedRecurrenceable, error) {
	rec := models.NewPatternedRecurrence()
	pattern := models.NewRecurrencePattern()
	interval := int32(1)
	pattern.SetInterval(&interval)

	switch recurrence {
	case "daily":
		patType := models.DAILY_RECURRENCEPATTERNTYPE
		pattern.SetTypeEscaped(&patType)
	case "weekdays":
		patType := models.WEEKLY_RECURRENCEPATTERNTYPE
		pattern.SetTypeEscaped(&patType)
		pattern.SetDaysOfWeek([]models.DayOfWeek{
			models.MONDAY_DAYOFWEEK, models.TUESDAY_DAYOFWEEK,
			models.WEDNESDAY_DAYOFWEEK, models.THURSDAY_DAYOFWEEK,
			models.FRIDAY_DAYOFWEEK,
		})
	case "weekly":
		patType := models.WEEKLY_RECURRENCEPATTERNTYPE
		pattern.SetTypeEscaped(&patType)
		dow := dayOfWeekFromTime(start)
		pattern.SetDaysOfWeek([]models.DayOfWeek{dow})
	case "monthly":
		patType := models.ABSOLUTEMONTHLY_RECURRENCEPATTERNTYPE
		pattern.SetTypeEscaped(&patType)
		day := int32(start.Day())
		pattern.SetDayOfMonth(&day)
	case "yearly":
		patType := models.ABSOLUTEYEARLY_RECURRENCEPATTERNTYPE
		pattern.SetTypeEscaped(&patType)
		day := int32(start.Day())
		pattern.SetDayOfMonth(&day)
		month := int32(start.Month())
		pattern.SetMonth(&month)
	default:
		return nil, fmt.Errorf("invalid recurrence %q: use daily, weekdays, weekly, monthly, or yearly", recurrence)
	}

	rec.SetPattern(pattern)

	// Set range: no end date (recur forever)
	recRange := models.NewRecurrenceRange()
	rangeType := models.NOEND_RECURRENCERANGETYPE
	recRange.SetTypeEscaped(&rangeType)
	startDate := serialization.NewDateOnly(start)
	recRange.SetStartDate(startDate)
	rec.SetRangeEscaped(recRange)

	return rec, nil
}

func dayOfWeekFromTime(t time.Time) models.DayOfWeek {
	switch t.Weekday() {
	case time.Sunday:
		return models.SUNDAY_DAYOFWEEK
	case time.Monday:
		return models.MONDAY_DAYOFWEEK
	case time.Tuesday:
		return models.TUESDAY_DAYOFWEEK
	case time.Wednesday:
		return models.WEDNESDAY_DAYOFWEEK
	case time.Thursday:
		return models.THURSDAY_DAYOFWEEK
	case time.Friday:
		return models.FRIDAY_DAYOFWEEK
	case time.Saturday:
		return models.SATURDAY_DAYOFWEEK
	default:
		// time.Weekday is only Sunday..Saturday; keep default for the compiler.
		return models.SATURDAY_DAYOFWEEK
	}
}

// formatRecurrence converts a recurrence pattern to a human-readable string.
func formatRecurrence(r models.PatternedRecurrenceable) string {
	if r.GetPattern() == nil {
		return ""
	}
	p := r.GetPattern()
	if p.GetTypeEscaped() == nil {
		return ""
	}

	interval := int32(1)
	if p.GetInterval() != nil {
		interval = *p.GetInterval()
	}

	switch *p.GetTypeEscaped() {
	case models.DAILY_RECURRENCEPATTERNTYPE:
		if interval == 1 {
			return "Daily"
		}
		return fmt.Sprintf("Every %d days", interval)
	case models.WEEKLY_RECURRENCEPATTERNTYPE:
		days := formatDaysOfWeek(p.GetDaysOfWeek())
		if interval == 1 {
			return fmt.Sprintf("Weekly on %s", days)
		}
		return fmt.Sprintf("Every %d weeks on %s", interval, days)
	case models.ABSOLUTEMONTHLY_RECURRENCEPATTERNTYPE:
		day := int32(1)
		if p.GetDayOfMonth() != nil {
			day = *p.GetDayOfMonth()
		}
		if interval == 1 {
			return fmt.Sprintf("Monthly on day %d", day)
		}
		return fmt.Sprintf("Every %d months on day %d", interval, day)
	case models.RELATIVEMONTHLY_RECURRENCEPATTERNTYPE:
		days := formatDaysOfWeek(p.GetDaysOfWeek())
		if interval == 1 {
			return fmt.Sprintf("Monthly on %s", days)
		}
		return fmt.Sprintf("Every %d months on %s", interval, days)
	case models.ABSOLUTEYEARLY_RECURRENCEPATTERNTYPE:
		day := int32(1)
		if p.GetDayOfMonth() != nil {
			day = *p.GetDayOfMonth()
		}
		if interval == 1 {
			return fmt.Sprintf("Yearly on day %d", day)
		}
		return fmt.Sprintf("Every %d years on day %d", interval, day)
	case models.RELATIVEYEARLY_RECURRENCEPATTERNTYPE:
		days := formatDaysOfWeek(p.GetDaysOfWeek())
		if interval == 1 {
			return fmt.Sprintf("Yearly on %s", days)
		}
		return fmt.Sprintf("Every %d years on %s", interval, days)
	default:
		return "Recurring"
	}
}

func formatDaysOfWeek(days []models.DayOfWeek) string {
	if len(days) == 0 {
		return ""
	}
	names := make([]string, 0, len(days))
	for _, d := range days {
		names = append(names, dayNameTitle.String(d.String()))
	}
	return strings.Join(names, ", ")
}
