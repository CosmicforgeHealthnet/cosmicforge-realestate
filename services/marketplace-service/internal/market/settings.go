package market

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

var accessNeeds = []string{"SCREEN_READER", "LARGE_TEXT", "HIGH_CONTRAST", "CAPTIONS", "KEYBOARD_ONLY", "REDUCED_MOTION", "SIGN_LANGUAGE", "STEP_FREE_ACCESS", "ASSISTED_SERVICE"}

// Language says how far the texts of the platform are translated.
type Language struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	State string `json:"state" schema:"enum=FULL|PLANNED"`
}

// languages: a planned one can be chosen now, so that people of the platform
// answer in it where they can; texts stay English until they are translated.
var languages = []Language{{"en", "English", "FULL"}, {"ha", "Hausa", "PLANNED"}, {"yo", "Yorùbá", "PLANNED"}, {"ig", "Igbo", "PLANNED"}, {"pcm", "Naijá", "PLANNED"}}

// Settings are how somebody wants to use Marketplace. Needs are private:
// only the platform's own helpers read them.
type Settings struct {
	Name      string     `json:"preferred_name"`
	Language  string     `json:"language" schema:"enum=en|ha|yo|ig|pcm"`
	View      string     `json:"view" schema:"enum=FULL|COMPACT|TEXT"`
	Needs     []string   `json:"needs"`
	Photo     *ids.ID    `json:"photo_media_id"`
	Version   int64      `json:"version"`
	UpdatedAt *time.Time `json:"updated_at"`
	Languages []Language `json:"languages"`
}

func (s *Service) settings(ctx context.Context, q database.Querier, account ids.ID) (Settings, error) {
	out := Settings{Language: "en", View: "FULL", Needs: []string{}, Languages: languages}
	err := q.QueryRow(ctx, `SELECT preferred_name,language,view,needs,photo_media_id,version,updated_at FROM market_settings WHERE account_id=$1`, account).Scan(&out.Name, &out.Language, &out.View, &out.Needs, &out.Photo, &out.Version, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return out, err
}

func (s *Service) mySettings(ctx context.Context, c *Call) (Settings, error) {
	return s.settings(ctx, s.RT.Pool, c.Account)
}

// SettingsInput replaces the settings. version is 0 the first time.
type SettingsInput struct {
	Version  int64    `json:"version" schema:"min=0"`
	Name     string   `json:"preferred_name" schema:"max=120"`
	Language string   `json:"language" schema:"required,enum=en|ha|yo|ig|pcm"`
	View     string   `json:"view" schema:"required,enum=FULL|COMPACT|TEXT"`
	Needs    []string `json:"needs" schema:"items=9"`
	Photo    *ids.ID  `json:"photo_media_id"`
}

func (s *Service) photoFirst(ctx context.Context, c *Call, in SettingsInput, _ string) (None, error) {
	for _, n := range in.Needs {
		if !slices.Contains(accessNeeds, n) {
			return None{}, bad("needs", "Choose from the listed needs.")
		}
	}
	if in.Photo == nil {
		return None{}, nil
	}
	return None{}, s.RT.VerifyEvidence(ctx, c.Account, []ids.ID{*in.Photo})
}

func (s *Service) saveSettings(ctx context.Context, tx pgx.Tx, c *Call, in SettingsInput, _ None) (Done[Settings], error) {
	if in.Needs == nil {
		in.Needs = []string{}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO market_settings AS p(account_id,preferred_name,language,view,needs,photo_media_id,updated_at) SELECT $1,$2,$3,$4,$5,$6,$8 WHERE $7::bigint=0 OR EXISTS (SELECT FROM market_settings WHERE account_id=$1)
 ON CONFLICT (account_id) DO UPDATE SET preferred_name=excluded.preferred_name,language=excluded.language,view=excluded.view,needs=excluded.needs,photo_media_id=excluded.photo_media_id,updated_at=excluded.updated_at,version=p.version+1 WHERE p.version=$7`,
		c.Account, in.Name, in.Language, in.View, in.Needs, in.Photo, in.Version, s.RT.Now())
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("SETTINGS_CHANGED", "Read the settings again.")
	}
	if err != nil {
		return Done[Settings]{}, err
	}
	out, err := s.settings(ctx, tx, c.Account)
	if err != nil {
		return Done[Settings]{}, err
	}
	return done(out, "market.settings.saved", "account", c.Account, map[string]any{"language": in.Language, "view": in.View})
}

// ChannelChoice switches one channel for one category of messages.
type ChannelChoice struct {
	Category string `json:"category" schema:"required,enum=ACCOUNT|TRANSACTIONAL|ACTIVITY"`
	Channel  string `json:"channel" schema:"required,enum=PUSH|EMAIL|SMS"`
	Enabled  bool   `json:"enabled"`
}

// QuietHours is a daily window in which only urgent messages arrive.
type QuietHours struct {
	Start    string `json:"start" schema:"required"`
	End      string `json:"end" schema:"required"`
	Timezone string `json:"timezone" schema:"required"`
}

// MessageSettings are kept by the Notification Service. Security messages
// are always sent.
type MessageSettings struct {
	Choices  []ChannelChoice `json:"preferences"`
	Quiet    *QuietHours     `json:"quiet_hours"`
	AlwaysOn []string        `json:"always_on_categories"`
}

// ChannelInput changes the named choices; quiet_hours null ends them.
type ChannelInput struct {
	Choices []ChannelChoice `json:"preferences" schema:"items=9"`
	Quiet   *QuietHours     `json:"quiet_hours"`
}

func (s *Service) channels(ctx context.Context, account ids.ID, method string, body any) (MessageSettings, error) {
	var out struct{ Data MessageSettings }
	if s.Notifications == nil {
		return out.Data, apperrors.Unavailable("Message settings cannot be read at the moment.")
	}
	err := s.Notifications.Do(ctx, httpx.Request{Method: method, Path: "/internal/v1/notifications/recipients/" + string(platform.DomainMarketplace) + "/" + account.String() + "/preferences", Body: body}, &out)
	if err != nil {
		return out.Data, httpx.ToAppError(err)
	}
	return out.Data, nil
}

func (s *Service) myChannels(ctx context.Context, c *Call) (MessageSettings, error) {
	return s.channels(ctx, c.Account, http.MethodGet, nil)
}

func (s *Service) setChannels(ctx context.Context, c *Call, in ChannelInput, _ string) (MessageSettings, error) {
	return s.channels(ctx, c.Account, http.MethodPut, in)
}

// HelpInput asks a person of the platform for help. They explain and guide;
// they never sign, pay or read a code for the customer.
type HelpInput struct {
	About     string  `json:"about" schema:"required,enum=IDENTITY_DOCUMENTS|APPLICATION|SIGNATURE|PAYMENT|ACCESSIBILITY|LANGUAGE|USING_THE_APP"`
	Statement string  `json:"statement" schema:"required,min=3,max=2000"`
	Reach     string  `json:"reach_me_by" schema:"required,enum=IN_APP|PHONE|SMS|EMAIL"`
	Record    *ids.ID `json:"record_id"`
}

func (s *Service) askHelp(ctx context.Context, tx pgx.Tx, c *Call, in HelpInput) (Done[CasePage], error) {
	p, err := s.settings(ctx, tx, c.Account)
	if err == nil && in.Record != nil {
		_, err = s.record(ctx, tx, c.Account, *in.Record)
	}
	if err != nil {
		return Done[CasePage]{}, err
	}
	out, err := s.openCase(ctx, tx, c.Account, newCase{area: "HELP", category: in.About, record: in.Record, statement: in.Statement + "\n\nReach by: " + in.Reach + ". Language: " + p.Language + "."})
	if err != nil {
		return Done[CasePage]{}, err
	}
	return done(out, "market.help.asked", "market_case", out.Case.ID, map[string]any{"about": in.About})
}

func (s *Service) settingRoutes() []Route {
	const tag = "Preferences and help"
	return []Route{
		get("/settings", tag, "Language, low-data view, accessibility needs, preferred name and photograph", s.mySettings),
		remote(s, "PUT", "/settings", tag, "Save them. COMPACT and TEXT are for little data; needs stay private", s.photoFirst, s.saveSettings),
		get("/settings/messages", tag, "Which messages arrive by push, email or SMS, and quiet hours", s.myChannels),
		remote(s, "PUT", "/settings/messages", tag, "Change them. Security messages are always sent", s.setChannels, func(_ context.Context, _ pgx.Tx, c *Call, in ChannelInput, v MessageSettings) (Done[MessageSettings], error) {
			return done(v, "market.settings.messages", "account", c.Account, map[string]any{"changed": len(in.Choices)})
		}),
		command(s, "POST", "/help-requests", tag, "Ask a person for help with documents, an application, a signature, a payment or accessibility. They guide and never act in my name", s.askHelp, created),
	}
}
