-- +goose Up
-- Optional provider notices only. Consent is scoped to the recipient and
-- category. Re-enabling creates a new grant, never reviving queued work.
ALTER TABLE notification_preferences
 DROP CONSTRAINT notification_preferences_channel_check,
 ADD COLUMN grant_id uuid,
 ADD CONSTRAINT notification_preferences_channel_check CHECK(channel IN ('PUSH','EMAIL','SMS','WHATSAPP')),
 ADD CONSTRAINT notification_preference_consent CHECK(
   (channel<>'WHATSAPP' OR recipient_domain='artisan') AND
   (grant_id IS NOT NULL)=(channel='WHATSAPP' AND enabled));
ALTER TABLE notification_deliveries
 DROP CONSTRAINT notification_deliveries_channel_check,
 ADD CONSTRAINT notification_deliveries_channel_check CHECK(channel IN ('PUSH','EMAIL','SMS','WHATSAPP'));
-- Only fixed, non-critical Provider templates may offer this channel.
ALTER TABLE notification_templates
 DROP CONSTRAINT notification_templates_channels_check,
 ADD CONSTRAINT notification_templates_channels_check CHECK(cardinality(channels)>0 AND channels <@ ARRAY['PUSH','EMAIL','SMS','WHATSAPP']
 AND (NOT ('WHATSAPP'=ANY(channels)) OR (category<>'SECURITY' AND push_body IS NOT NULL AND cardinality(required_variables)=0
 AND starts_with(template_key,'artisan.provider_') AND version=1 AND locale='en')));
UPDATE notification_templates SET channels=array_append(channels,'WHATSAPP')
 WHERE starts_with(template_key,'artisan.provider_') AND category<>'SECURITY' AND version=1 AND locale='en'
 AND push_body IS NOT NULL AND cardinality(required_variables)=0 AND created_by_service='notification-service';
-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM notification_preferences WHERE channel='WHATSAPP') OR
 EXISTS(SELECT FROM notification_deliveries WHERE channel='WHATSAPP') THEN
 RAISE EXCEPTION 'retain notification consent and delivery decisions';
 END IF;
END $$;
-- +goose StatementEnd
UPDATE notification_templates SET channels=array_remove(channels,'WHATSAPP') WHERE 'WHATSAPP'=ANY(channels);
ALTER TABLE notification_templates DROP CONSTRAINT notification_templates_channels_check,
 ADD CONSTRAINT notification_templates_channels_check CHECK(cardinality(channels)>0 AND channels <@ ARRAY['PUSH','EMAIL','SMS']);
ALTER TABLE notification_preferences DROP CONSTRAINT notification_preference_consent,
 DROP COLUMN grant_id, DROP CONSTRAINT notification_preferences_channel_check,
 ADD CONSTRAINT notification_preferences_channel_check CHECK(channel IN ('PUSH','EMAIL','SMS'));
ALTER TABLE notification_deliveries DROP CONSTRAINT notification_deliveries_channel_check,
 ADD CONSTRAINT notification_deliveries_channel_check CHECK(channel IN ('PUSH','EMAIL','SMS'));
