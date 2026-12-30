import 'package:dio/dio.dart';
import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/owner_operations.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const property = '0193bc5e-f780-7000-8000-000000000001',
      id = '0193bc5e-f780-7000-8000-000000000002',
      other = '0193bc5e-f780-7000-8000-000000000003';
  final session = Session(
    accountId: other,
    id: id,
    accessToken: 'fixture-canonical',
    refreshToken: 'fixture-refresh',
    expiresAt: DateTime.now().add(const Duration(minutes: 10)),
  );
  const common = {'id': id, 'property_id': property, 'status': 'DRAFT'};
  final rental = {
    ...common,
    'status': 'UNDER_REVIEW',
    'listing_id': other,
    'customer_ref_id': id,
    'version': 1,
    'created_at': '2026-04-04T10:00:00Z',
    'term_months': 12,
    'allowed_next_statuses': [
      'APPROVED',
      'CONDITIONAL',
      'DECLINED',
      'INFO_REQUESTED',
    ],
    'participants': [
      {
        'id': id,
        'display_name': 'Applicant',
        'role': 'PRIMARY',
        'identity_verification_linked': true,
      },
    ],
    'screening_policy': {
      'version_no': 1,
      'criteria': [
        {'type': 'MAX_OCCUPANTS', 'int_value': 3},
      ],
    },
    'screening_results': [],
    'decisions': [],
    'offers': [],
    'evidence': [],
  };
  test(
    'rental decisions require a human selection and specific reasons or conditions',
    () {
      final app = RentalApplication(rental);
      expect(app.title, 'Applicant');
      expect(app.mayDraft, isFalse);
      expect(
        app.allows(ReviewCommand.decision, {'decision': 'APPROVED'}),
        isTrue,
      );
      expect(
        app.allows(ReviewCommand.decision, {'decision': 'CONDITIONAL'}),
        isFalse,
      );
      expect(
        app.allows(ReviewCommand.decision, {
          'decision': 'CONDITIONAL',
          'conditions': ['Provide references'],
        }),
        isTrue,
      );
      expect(
        app.allows(ReviewCommand.decision, {
          'decision': 'DECLINED',
          'reason_codes': ['OTHER_LAWFUL_REASON'],
        }),
        isFalse,
      );
      expect(
        app.allows(ReviewCommand.decision, {
          'decision': 'DECLINED',
          'reason_codes': ['OCCUPANCY_LIMIT'],
        }),
        isTrue,
      );
      expect(
        app.allows(ReviewCommand.decision, {'decision': 'WAITLISTED'}),
        isFalse,
      );
      expect(
        RentalApplication({
          ...rental,
          'status': 'APPROVED',
          'allowed_next_statuses': [],
        }).mayDraft,
        isTrue,
      );
    },
  );
  test(
    'only assess criteria on this application and request evidence from its participants',
    () {
      final app = RentalApplication(rental);
      bool assess(String criterion, String source) =>
          app.allows(ReviewCommand.screening, {
            'results': [
              {'criterion': criterion, 'outcome': 'MET', 'source': source},
            ],
          });
      expect(assess('MAX_OCCUPANTS', 'EVIDENCE_REVIEWED'), isTrue);
      expect(assess('PETS_ALLOWED', 'EVIDENCE_REVIEWED'), isFalse);
      expect(assess('MAX_OCCUPANTS', 'AUTOMATED_FLAG'), isFalse);
      bool request(String ref, int days) => app.allows(ReviewCommand.evidence, {
        'items': [
          {
            'evidence_type': 'REFERENCE_LETTER',
            'participant_id': ref,
            'due_in_days': days,
          },
        ],
      });
      expect(request(id, 7), isTrue);
      expect(request(other, 7), isFalse);
      expect(request(id, 31), isFalse);
      expect(
        () => RentalApplication({
          ...rental,
          'allowed_next_statuses': ['INVALID'],
        }),
        throwsA(Problem.contract),
      );
    },
  );
  const enquiry = {
    'id': id,
    'property_id': property,
    'status': 'NEW',
    'listing_id': other,
    'customer_ref_id': other,
    'customer_display_name': 'Test Tenant',
    'version': 4,
    'priority': 'NORMAL',
    'channel': 'MARKETPLACE',
    'created_at': '2026-04-04T10:00:00Z',
    'allowed_next_statuses': ['ACKNOWLEDGED', 'CLOSED_LOST'],
  };
  test(
    'lead actions require a known transition and a configured loss reason',
    () {
      final lead = Inquiry(enquiry);
      expect(lead.allows(LeadAction.acknowledge, {}), isTrue);
      expect(
        lead.allows(LeadAction.qualify, {'outcome': 'QUALIFIED'}),
        isFalse,
      );
      expect(
        lead.allows(LeadAction.close, {
          'outcome': 'CLOSED_LOST',
          'reason_code': 'FREE_TEXT',
        }),
        isFalse,
      );
      expect(
        lead.allows(LeadAction.close, {
          'outcome': 'CLOSED_LOST',
          'reason_code': 'DATES_MISMATCH',
        }),
        isTrue,
      );
      expect(
        lead.allows(LeadAction.close, {
          'outcome': 'CLOSED_WON',
          'reason_code': 'SIGNED',
        }),
        isFalse,
      );
      expect(
        () => Inquiry({...enquiry, 'status': 'UNRECOGNISED'}),
        throwsA(Problem.contract),
      );
      expect(
        () => Inquiry({
          ...enquiry,
          'allowed_next_statuses': ['UNKNOWN'],
        }),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'private follow-up applies the revision and rejects a different customer on receipt',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var writes = 0;
      const change = {'priority': 'HIGH', 'note': 'Follow up tomorrow'};
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        if (r.uri.path.endsWith('/auth/origin-access')) {
          res.write(
            jsonEncode({
              'data': {'origin': 'OWNER', 'access_token': 'fixture-owner'},
            }),
          );
        } else {
          expect(r.uri.path, '/api/v1/owner/inquiries/$id');
          expect(r.method, 'PATCH');
          expect(r.headers.value('Authorization'), 'Bearer fixture-owner');
          expect(r.headers.value('If-Match'), '"4"');
          expect(jsonDecode(body), change);
          writes++;
          res.write(
            jsonEncode({
              'data': {
                ...enquiry,
                'version': 5,
                'priority': 'HIGH',
                if (writes > 1) 'customer_ref_id': id,
              },
            }),
          );
        }
        await res.close();
      });
      final lead = Inquiry(enquiry);
      Future<Inquiry> save() =>
          api.updateInquiry(session, lead, LeadAction.note, change, other);
      expect((await save()).priority, 'HIGH');
      await expectLater(save(), throwsA(Problem.contract));
      await expectLater(
        api.updateInquiry(session, lead, LeadAction.note, {
          ...change,
          'customer_ref_id': id,
        }, other),
        throwsA(Problem.invalid),
      );
      expect(writes, 2);
    },
  );
  test(
    'viewing slots validate duration, capacity, time conversion and listing scope',
    () {
      final start = DateTime(2030, 2, 21, 9, 30);
      final end = start.add(const Duration(hours: 8));
      final fields = VisitWindow.input(
        start,
        end,
        'OPEN_HOUSE',
        200,
        ' Meeting point ',
      );
      expect(fields['notes'], 'Meeting point');
      expect(fields['starts_at'], start.toUtc().toIso8601String());
      final raw = {
        ...fields,
        'listing_id': other,
        'id': id,
        'host_type': 'OWNER',
        'status': 'OPEN',
        'booked': 1,
      };
      expect(VisitWindow(raw, other).start.isAtSameMomentAs(start), isTrue);
      expect(() => VisitWindow(raw, id), throwsA(Problem.contract));
      expect(
        () => VisitWindow.input(
          start,
          end.add(const Duration(minutes: 1)),
          'OPEN_HOUSE',
          1,
          '',
        ),
        throwsA(Problem.invalid),
      );
      expect(
        () => VisitWindow.input(start, end, 'OPEN_HOUSE', 201, ''),
        throwsA(Problem.invalid),
      );
      expect(
        () => VisitWindow.input(end, start, 'PHYSICAL', 1, ''),
        throwsA(Problem.invalid),
      );
      expect(
        () => VisitWindow.input(start, end, 'UNSUPPORTED', 1, ''),
        throwsA(Problem.invalid),
      );
    },
  );
  test(
    'viewings respect confirmation, visitor codes, schedule limits and attendance',
    () {
      final start = DateTime.now().toUtc().add(const Duration(days: 2));
      final raw = <String, dynamic>{
        'id': id,
        'listing_id': other,
        'property_id': property,
        'customer_ref_id': other,
        'customer_display_name': 'Visitor',
        'version': 1,
        'host_type': 'OWNER',
        'status': 'REQUESTED',
        'occupied': true,
        'occupant_consent_recorded': false,
        'mode': 'PHYSICAL',
        'access_code_issued': false,
        'video_session': 'NOT_APPLICABLE',
        'attendance': [],
        'starts_at': start.toIso8601String(),
        'ends_at': start.add(const Duration(hours: 1)).toIso8601String(),
        'allowed_next_statuses': [
          'CONFIRMED',
          'RESCHEDULED',
          'NO_SHOW',
          'CANCELLED',
        ],
      };
      final visit = Viewing(raw);
      expect(visit.allows(VisitAction.approve, {}), isTrue);
      expect(
        visit.allows(VisitAction.outcome, {
          'outcome': 'NO_SHOW',
          'safety_flag': false,
        }),
        isFalse,
      );
      expect(
        visit.allows(VisitAction.cancel, {'reason_code': 'FREE_TEXT'}),
        isFalse,
      );
      expect(
        visit.allows(VisitAction.cancel, {'reason_code': 'SAFETY_CONCERN'}),
        isTrue,
      );
      expect(visit.allows(VisitAction.host, {'host_type': 'MANAGER'}), isFalse);
      expect(
        visit.allows(VisitAction.host, {
          'host_type': 'MANAGER',
          'host_ref_id': id,
        }),
        isTrue,
      );
      expect(
        visit.allows(VisitAction.consent, {'consent_ref': 'signed notice'}),
        isTrue,
      );
      expect(
        visit.allows(VisitAction.reschedule, {
          'starts_at': start.toIso8601String(),
          'ends_at': start.add(const Duration(hours: 5)).toIso8601String(),
        }),
        isFalse,
      );
      final approved = Viewing({
        ...raw,
        'status': 'CONFIRMED',
        'access_code_issued': true,
        'allowed_next_statuses': ['CHECKED_IN'],
      });
      expect(approved.allows(VisitAction.approve, {}), isFalse);
      expect(approved.allows(VisitAction.checkIn, {}), isFalse);
      expect(
        approved.allows(VisitAction.checkIn, {'access_code': '123456'}),
        isTrue,
      );
      final checkedIn = Viewing({
        ...raw,
        'status': 'CHECKED_IN',
        'allowed_next_statuses': ['COMPLETED'],
      });
      expect(
        checkedIn.allows(VisitAction.outcome, {
          'outcome': 'COMPLETED',
          'rating': 5,
          'safety_flag': true,
        }),
        isTrue,
      );
      expect(
        checkedIn.allows(VisitAction.outcome, {
          'outcome': 'COMPLETED',
          'rating': 6,
          'safety_flag': false,
        }),
        isFalse,
      );
    },
  );
  const listing = {
    ...common,
    'title': 'Garden flat',
    'transaction_type': 'RENT_LONG_TERM',
    'version': 2,
    'allowed_next_statuses': ['ARCHIVED'],
  };
  test(
    'availability respects current transitions, dates and sale-only states',
    () {
      const raw = {
        'version': 5,
        'status': 'AVAILABLE',
        'allowed_next_statuses': [
          'SOLD',
          'OFF_MARKET',
          'APPLICATION_UNDER_REVIEW',
        ],
        'available_from': '2027-02-01',
      };
      final window = MarketWindow(raw, 'RENT_LONG_TERM');
      expect(window.choices, ['AVAILABLE', 'OFF_MARKET']);
      expect(window.canConfirm, isTrue);
      expect(MarketWindow(raw, 'SALE').choices, contains('SOLD'));
      expect(
        () => window.input('AVAILABLE', '2027-04-04', '2027-03-04', ''),
        throwsA(Problem.invalid),
      );
      expect(
        () => window.input('SOLD', null, null, ''),
        throwsA(Problem.invalid),
      );
      expect(window.input('OFF_MARKET', null, null, ' Renovation '), {
        'status': 'OFF_MARKET',
        'note': 'Renovation',
      });
      expect(
        () => MarketWindow({...raw, 'available_from': '2027-02-31'}, 'SALE'),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'estimate rejects a cross-listing response and keeps deposits separate',
    () {
      const data = {
        'listing_id': id,
        'pricing_version_id': other,
        'cost': {
          'currency': 'NGN',
          'upfront_total_minor': 23000,
          'refundable_total_minor': 3000,
          'term_total_minor': 20000,
          'recurring_per_cycle_minor': 20000,
          'cycle': 'MONTHLY',
          'lines': [],
        },
      };
      expect(() => ListingEstimate(data, other), throwsA(Problem.contract));
      final v = ListingEstimate(data, id);
      expect(v.refundable, 3000);
      expect(v.total, 20000);
      expect(v.optional, isEmpty);
      expect(v.upfront, 23000);
    },
  );
  test(
    'publication command covers the intermediate review and respects administrative pauses',
    () {
      final ready = OwnerListing({
        ...listing,
        'allowed_next_statuses': ['READY_FOR_REVIEW', 'ARCHIVED'],
      }, detail: true);
      expect(ready.actions, contains(ListingAction.publish));
      final blocked = OwnerListing({
        ...listing,
        'status': 'PAUSED',
        'pause_source': 'ADMIN',
        'allowed_next_statuses': ['PUBLISHED'],
      }, detail: true);
      expect(blocked.actions, isEmpty);
    },
  );
  test(
    'listing media retains the selected cover, refuses duplicates and excludes private records',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      final draft = OwnerListing({
        ...listing,
        'media': [
          {'media_id': other, 'position': 0, 'is_cover': false},
          {'media_id': id, 'position': 1, 'is_cover': true},
        ],
      }, detail: true);
      expect(draft.media, [id, other]);
      var calls = 0;
      server.listen((r) async {
        calls++;
        final res = r.response;
        res.headers.contentType = ContentType.json;
        await r.drain<void>();
        if (r.uri.path.endsWith('/auth/origin-access')) {
          res.write(
            jsonEncode({
              'data': {'origin': 'OWNER', 'access_token': 'fixture-owner'},
            }),
          );
        } else {
          expect(r.uri.path, '/api/v1/owner/properties/$property/media');
          res.write(
            jsonEncode({
              'data': [
                {
                  'id': id,
                  'media_id': other,
                  'purpose': 'PHOTO',
                  'media_status': 'READY',
                },
                {
                  'id': other,
                  'media_id': id,
                  'purpose': 'DOCUMENT',
                  'media_status': 'READY',
                },
              ],
              'page': {'has_more': false},
            }),
          );
        }
        await res.close();
      });
      await expectLater(
        api.setPhotos(session, draft, [other, other]),
        throwsA(Problem.invalid),
      );
      expect((await api.propertyPhotos(session, draft)).single.media, other);
      expect(calls, 2);
    },
  );
  test(
    'unit hierarchy enforces the owning property and rejects self-parenting',
    () {
      const raw = {
        'id': id,
        'property_id': property,
        'unit_type': 'ROOM',
        'parent_unit_id': other,
        'label': 'Bedroom 2',
        'version': 1,
        'status': 'ACTIVE',
      };
      final room = OwnerUnit(raw, property);
      expect(room.parent, other);
      expect(() => OwnerUnit(raw, other), throwsA(Problem.contract));
      expect(
        () => OwnerUnit({...raw, 'parent_unit_id': id}, property),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'business performance binds the mapped property and exact period without converting missing rates into zero',
    () {
      const mapped = PropertyDetails(
        id: property,
        title: 'Office',
        status: 'ACTIVE',
        timezone: 'Africa/Lagos',
        version: 1,
        kind: WorkspaceKind.business,
        sourceId: other,
      );
      const raw = {
        'property_id': other,
        'date_from': '2026-03-01',
        'date_to': '2026-03-31',
        'occupancy_bps': null,
        'available_room_nights': 12,
        'sold_room_nights': 0,
        'cancellation_rate_bps': null,
        'no_show_rate_bps': null,
      };
      final metrics = CompanyPerformance(
        raw,
        mapped,
        '2026-03-01',
        '2026-03-31',
      );
      expect(metrics.values['occupancy_bps'], isNull);
      expect(metrics.values['sold_room_nights'], 0);
      expect(
        () => CompanyPerformance(
          {...raw, 'property_id': property},
          mapped,
          '2026-03-01',
          '2026-03-31',
        ),
        throwsA(Problem.contract),
      );
      expect(
        () => CompanyPerformance(raw, mapped, '2026-02-01', '2026-03-31'),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'company professional quotes stay bound to the current membership and canonical property',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      const workspace = Workspace(
        id: id,
        title: 'Company',
        kind: WorkspaceKind.business,
        status: 'ACTIVE',
        role: 'REPRESENTATIVE',
        verification: 'VERIFIED',
        membershipVersion: 2,
      );
      Session active(int version) => Session(
        accountId: other,
        id: other,
        accessToken: 'fixture-workspace',
        refreshToken: 'fixture',
        workspaceId: id,
        membershipVersion: version,
        expiresAt: DateTime.now().add(const Duration(minutes: 10)),
      );
      final intent = api.newRequestReference();
      expect(uuidV7.hasMatch(intent), isTrue);
      var calls = 0;
      server.listen((r) async {
        calls++;
        final res = r.response;
        res.headers.contentType = ContentType.json;
        expect(r.headers.value('Authorization'), 'Bearer fixture-workspace');
        final body = await utf8.decoder.bind(r).join();
        if (r.method == 'GET') {
          expect(
            r.uri.path,
            '/api/v1/property-operations/business/professional-services/offerings',
          );
          res.write(
            jsonEncode({
              'data': {
                'items': [
                  {
                    'id': other,
                    'service': 'SURVEY',
                    'title': 'Boundary survey',
                    'provider_name': 'Fixture practice',
                    'jurisdictions': ['NG'],
                    'consultation_modes': ['ONSITE'],
                    'accepting': true,
                    'verified_firm': false,
                  },
                ],
                'next_cursor': null,
              },
            }),
          );
        } else {
          expect(
            r.uri.path,
            '/api/v1/property-operations/business/professional-services/requests',
          );
          final input = jsonDecode(body);
          expect(input['origin_id'], intent);
          expect(input['property_ref'], property);
          expect(input['confidential'], true);
          expect(r.headers.value('Idempotency-Key'), intent);
          res.write(
            jsonEncode({
              'data': {...input, 'id': other, 'state': 'SUBMITTED'},
            }),
          );
        }
        await res.close();
      });
      await expectLater(
        api.professionalPage(active(1), workspace, requests: false),
        throwsA(Problem.denied),
      );
      final page = await api.professionalPage(
        active(2),
        workspace,
        requests: false,
      );
      final item = page.rows.single as Offering;
      final result = await api.requestQuote(
        active(2),
        workspace,
        item,
        const PropertySummary(property, 'VERIFIED', 1),
        'NG',
        'Fixture',
        'Boundary check',
        'Inspect the whole boundary',
        intent,
      );
      expect(result.state, 'SUBMITTED');
      expect(calls, 2);
    },
  );
  test(
    'report figures keep currencies separate and reject missing counts and wrong periods',
    () {
      final data = <String, dynamic>{
        'from': '2026-03-01',
        'to': '2026-03-31',
        'sources': 'Fixture',
        'properties': 4,
        'rentable_units': 2,
        'occupied_units': 1,
        'active_tenancies': 1,
        'open_maintenance': 0,
        'open_disputes': 0,
        'overdue_obligations': 0,
        'occupancy_bps': 5000,
        for (final key in [
          'rent_due',
          'rent_collected',
          'arrears',
          'deposits_held',
          'maintenance_spend',
          'professional_fees',
          'net_income',
        ])
          key: <String, dynamic>{'NGN': 100, 'USD': 25},
      };
      final figures = PortfolioFigures(data, '2026-03-01', '2026-03-31');
      expect(figures.balances['rent_due'], {'NGN': 100, 'USD': 25});
      expect(
        () => PortfolioFigures(data, '2026-03-02', '2026-03-31'),
        throwsA(Problem.contract),
      );
      expect(
        () => PortfolioFigures(
          {...data, 'occupied_units': null},
          '2026-03-01',
          '2026-03-31',
        ),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'report download rechecks authorisation, carries no bearer and refuses redirects or non-PDF content',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var attempts = 0;
      final raw = {
        'id': id,
        'from': '2026-04-01',
        'to': '2026-04-30',
        'created_at': '2026-05-01T10:00:00Z',
        'report_type': 'OCCUPANCY',
        'status': 'READY',
      };
      server.listen((r) async {
        final res = r.response;
        await r.drain<void>();
        res.headers.contentType = ContentType.json;
        if (r.uri.path.endsWith('/auth/origin-access')) {
          res.write(
            jsonEncode({
              'data': {'access_token': 'fixture-owner', 'origin': 'OWNER'},
            }),
          );
        } else if (r.uri.path == '/file') {
          expect(r.headers.value('Authorization'), isNull);
          attempts++;
          if (attempts == 1) {
            res.statusCode = 302;
            res.headers.set('location', '/unexpected');
          } else {
            res.write(attempts == 2 ? 'wrong data' : '%PDF-1.7 fixture');
          }
        } else {
          expect(r.uri.path, '/api/v1/owner/reports/$id');
          expect(r.headers.value('Authorization'), 'Bearer fixture-owner');
          res.write(
            jsonEncode({
              'data': {
                ...raw,
                'download_url': 'http://127.0.0.1:${server.port}/file',
                'download_expires_at': DateTime.now()
                    .toUtc()
                    .add(const Duration(minutes: 1))
                    .toIso8601String(),
              },
            }),
          );
        }
        await res.close();
      });
      final reference = SavedReport(raw);
      await expectLater(
        api.reportFile(session, reference, CancelToken()),
        throwsA(Problem.unavailable),
      );
      await expectLater(
        api.reportFile(session, reference, CancelToken()),
        throwsA(Problem.contract),
      );
      expect(
        utf8.decode(await api.reportFile(session, reference, CancelToken())),
        '%PDF-1.7 fixture',
      );
      expect(attempts, 3);
    },
  );
  test(
    'transaction-specific details preserve undisplayed attributes and reject malformed terms',
    () {
      final row = OwnerListing({
        ...listing,
        'details': {
          'parking_spaces': 1,
          'highlights': ['Garden'],
          'pets_allowed': true,
        },
      }, detail: true);
      expect(
        applyListingTerms(row, {
          'pets_allowed': 'NO',
          'max_occupants': '2',
          'min_term_months': '6',
          'max_guests': '3',
        }),
        {
          'parking_spaces': 1,
          'highlights': ['Garden'],
          'pets_allowed': false,
          'max_occupants': 2,
          'min_term_months': 6,
        },
      );
      expect(
        () => applyListingTerms(row, {'min_term_months': '0'}),
        throwsFormatException,
      );
      final stay = OwnerListing({
        ...listing,
        'transaction_type': 'SHORT_LET',
      }, detail: true);
      expect(
        () => applyListingTerms(stay, {'check_in_time': '24:00'}),
        throwsFormatException,
      );
      expect(
        applyListingTerms(stay, {'check_in_time': '14:00', 'max_guests': '3'}),
        {'check_in_time': '14:00', 'max_guests': 3},
      );
    },
  );
  test('parses exact kobo without rounding and rejects fractional kobo', () {
    expect(parseListingAmount('89000.09'), 8900009);
    expect(parseListingAmount('1.5'), 150);
    for (final invalid in [
      '0',
      '0.001',
      '-1',
      '1e9',
      '1,000',
      '1000000000000.01',
    ]) {
      expect(parseListingAmount(invalid), isNull);
    }
  });
  test(
    'tenancy balance is unavailable when absent and obligations stay bound to the lease',
    () {
      final lease = OwnerTenancy({
        ...common,
        'status': 'ACTIVE',
        'agreement_id': other,
        'tenant_display_name': 'Occupant',
        'start_date': '2026-01-01',
        'frequency': 'MONTHLY',
        'currency': 'NGN',
        'rent_minor': 100,
        'recurring_fees_minor': 0,
      });
      expect(lease.outstanding, isNull);
      final item = {
        'id': id,
        'tenancy_id': other,
        'kind': 'RENT',
        'status': 'OPEN',
        'currency': 'NGN',
        'amount_minor': 100,
        'paid_minor': 0,
        'refunded_minor': 0,
        'due_date': '2026-02-01',
      };
      expect(() => RentDue(item, lease.id), throwsA(Problem.contract));
      expect(RentDue(item, other).amount, 100);
      expect(
        () => RentDue({...item, 'due_date': '2026-02-31'}, other),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'stay preserves arrival and departure separately from actual check-in',
    () {
      final stay = Stay({
        ...common,
        'listing_id': other,
        'version': 1,
        'currency': 'NGN',
        'payment_collection': 'OFF_PLATFORM',
        'total_minor': 125000,
        'paid_minor': 0,
        'refund_due_minor': 0,
        'refunded_minor': 0,
        'extensions_total_minor': 0,
        'check_in': '2026-08-03',
        'check_out': '2026-08-06',
        'guests': 2,
      });
      expect(stay.inAt, isEmpty);
      expect(stay.departure, '2026-08-06');
      final job = {
        'id': property,
        'booking_id': stay.id,
        'version': 1,
        'listing_id': stay.listing,
        'status': 'SCHEDULED',
        'job_type': 'CLEANING',
        'assignee_type': 'OWNER',
        'scheduled_for': '2026-08-06T12:00:00Z',
        'checklist': <String>[],
      };
      expect(StayEntry(StayTab.jobs, job, stay).id, property);
      for (final mismatch in [
        {'booking_id': other},
        {'listing_id': property},
      ]) {
        expect(
          () => StayEntry(StayTab.jobs, {...job, ...mismatch}, stay),
          throwsA(Problem.contract),
        );
      }
      final claim = {
        ...job,
        'claimed_minor': 100,
        'paid_minor': 0,
        'items': <Map<String, dynamic>>[],
        'currency': 'NGN',
      };
      expect(StayEntry(StayTab.claims, claim, stay).booking, stay.id);
      expect(
        () => StayEntry(StayTab.claims, {...claim, 'currency': 'USD'}, stay),
        throwsA(Problem.contract),
      );
    },
  );
  test(
    'owner listing filters, version checks, preview denial and stale record safeguards',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      var reads = 0;
      var writes = 0;
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        final path = r.uri.path;
        if (path.endsWith('/auth/origin-access')) {
          expect(jsonDecode(body), {'origin': 'OWNER'});
          res.write(
            jsonEncode({
              'data': {'origin': 'OWNER', 'access_token': 'fixture-owner'},
            }),
          );
        } else {
          expect(r.headers.value('Authorization'), 'Bearer fixture-owner');
          if (path.endsWith('/listings')) {
            reads++;
            expect(r.uri.queryParameters['status'], 'DRAFT');
            expect(r.uri.queryParameters['limit'], '20');
            res.write(
              jsonEncode({
                'data': [listing],
                'page': {'has_more': true, 'next_cursor': 'next'},
              }),
            );
          } else if (path.endsWith('/$id/preview')) {
            expect(r.method, 'POST');
            res.write(
              jsonEncode({
                'data': {
                  'snapshot': {'title': 'Garden flat'},
                  'problems': [
                    {'message': 'Add photos'},
                  ],
                  'publishable': false,
                },
              }),
            );
          } else if (path.endsWith('/$id/pricing')) {
            writes++;
            expect(r.method, 'PUT');
            expect(r.headers.value('If-Match'), '"0"');
            res.write(
              jsonEncode({
                'data': {'listing_id': other, 'version': 1, 'active': null},
              }),
            );
          } else if (r.method == 'PATCH') {
            writes++;
            expect(r.headers.value('If-Match'), '"2"');
            res.statusCode = 412;
            res.write(
              jsonEncode({
                'error': {'code': 'VERSION_CONFLICT'},
              }),
            );
          } else {
            res.write(
              jsonEncode({
                'data': {...listing, 'property_id': other},
              }),
            );
          }
        }
        await res.close();
      });
      final result = await api.records(
        session,
        OwnerTool.listings,
        status: 'DRAFT',
      );
      expect(result.next, 'next');
      await expectLater(
        api.records(
          session,
          OwnerTool.listings,
          status: 'DRAFT',
          cursor: 'next',
        ),
        throwsA(Problem.contract),
      );
      expect(reads, 2);
      await expectLater(
        api.record(session, OwnerTool.listings, result.rows.single),
        throwsA(Problem.contract),
      );
      final draft = OwnerListing(listing, detail: true);
      expect(draft.actions, [ListingAction.archive]);
      final preview = await api.preview(session, draft);
      expect(preview.canPublish, isFalse);
      expect(preview.problems, ['Add photos']);
      await expectLater(
        api.reviseListing(
          session,
          draft,
          action: ListingAction.publish,
          key: api.newIntent(),
        ),
        throwsA(Problem.invalid),
      );
      await expectLater(
        api.reviseListing(
          session,
          draft,
          title: 'Other title',
          description: '',
        ),
        throwsA(Problem.conflict),
      );
      await expectLater(
        api.price(
          session,
          draft,
          version: 0,
          change: {'base_amount_minor': 400},
        ),
        throwsA(Problem.contract),
      );
      expect(writes, 2);
    },
  );
  test(
    'maintenance request binds property, priority, identity and intent to the receipt',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      final key = api.newIntent();
      const input = {
        'title': 'Water leak',
        'priority': 'HIGH',
        'category': 'PLUMBING',
        'description': 'Leak by the sink.',
      };
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        if (r.uri.path.endsWith('/auth/origin-access')) {
          res.write(
            jsonEncode({
              'data': {'origin': 'OWNER', 'access_token': 'fixture-owner'},
            }),
          );
        } else {
          expect(r.uri.path, '/api/v1/owner/maintenance');
          expect(jsonDecode(body), {...input, 'property_id': property});
          expect(r.headers.value('Idempotency-Key'), key);
          res.statusCode = 201;
          res.write(
            jsonEncode({
              'data': {
                ...input,
                ...common,
                'status': 'OPEN',
                'responsibility': 'OWNER',
                'version': 1,
                'currency': 'NGN',
                'created_at': '2026-08-01T10:00:00Z',
              },
            }),
          );
        }
        await res.close();
      });
      final result = await api.createRecord(
        session,
        OwnerTool.maintenance,
        property,
        input,
        key,
      );
      expect(result.status, 'OPEN');
    },
  );
  test(
    'maintenance decisions pin the version, reject swapped records and block implicit payment',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() => server.close(force: true));
      addTearDown(api.close);
      const raw = {
        'id': id,
        'property_id': property,
        'title': 'Leak',
        'category': 'PLUMBING',
        'priority': 'HIGH',
        'description': 'Leak by sink',
        'version': 2,
        'currency': 'NGN',
        'status': 'OPEN',
        'responsibility': 'PENDING_REVIEW',
        'created_at': '2026-10-12T10:00:00Z',
      };
      final ticket = MaintenanceTicket(raw);
      final intent = api.newIntent();
      int writes = 0;
      server.listen((r) async {
        final res = r.response;
        res.headers.contentType = ContentType.json;
        final body = await utf8.decoder.bind(r).join();
        if (r.uri.path.endsWith('/auth/origin-access')) {
          res.write(
            jsonEncode({
              'data': {'origin': 'OWNER', 'access_token': 'fixture-owner'},
            }),
          );
        } else {
          writes++;
          expect(r.uri.path, '/api/v1/owner/maintenance/$id');
          expect(r.headers.value('Authorization'), 'Bearer fixture-owner');
          expect(r.headers.value('If-Match'), '"2"');
          expect(r.headers.value('Idempotency-Key'), intent);
          expect(r.method, 'PATCH');
          expect(jsonDecode(body), {
            'priority': 'HIGH',
            'responsibility': 'OWNER',
          });
          if (writes == 1) {
            res.statusCode = 409;
            res.write(
              jsonEncode({
                'error': {'code': 'VERSION_CONFLICT'},
              }),
            );
          } else {
            res.write(
              jsonEncode({
                'data': {...raw, 'id': other, 'status': 'TRIAGED'},
              }),
            );
          }
        }
        await res.close();
      });
      Future<MaintenanceTicket> send(
        RepairAction a,
        Map<String, dynamic> input,
      ) => api.repairUpdate(session, ticket, a, input, intent);
      await expectLater(
        send(RepairAction.approve, {
          'decision': 'APPROVE',
          'payment_collection': 'PLATFORM',
        }),
        throwsA(Problem.invalid),
      );
      await expectLater(
        send(RepairAction.review, {'decision': 'ACCEPT'}),
        throwsA(Problem.invalid),
      );
      await expectLater(
        send(RepairAction.update, {'event_type': 'PAYMENT_ACKNOWLEDGED'}),
        throwsA(Problem.invalid),
      );
      const assessment = {'priority': 'HIGH', 'responsibility': 'OWNER'};
      await expectLater(
        send(RepairAction.triage, assessment),
        throwsA(Problem.conflict),
      );
      await expectLater(
        send(RepairAction.triage, assessment),
        throwsA(Problem.contract),
      );
      expect(writes, 2);
    },
  );
}
