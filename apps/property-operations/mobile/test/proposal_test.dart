import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const work = '0193bc5e-f780-7000-8000-000000000001',
      request = '0193bc5e-f780-7000-8000-000000000002',
      quote = '0193bc5e-f780-7000-8000-000000000003',
      mandate = '0193bc5e-f780-7000-8000-000000000004';
  final proposal = <String, dynamic>{
    'id': quote,
    'state': 'ISSUED',
    'digest': 'a' * 64,
    'currency': 'NGN',
    'request_id': request,
    'amount_minor': 5000000,
    'lines': [
      {
        'code': 'WORK',
        'amount_minor': 5000000,
        'component': 'MILESTONE',
        'description': 'Inspect property',
        'rate_minor': 0,
      },
    ],
    'basis': 'FIXED',
    'revision': 1,
    'deliverables': ['Signed report'],
    'assumptions': '',
    'exclusions': '',
    'reliance': 'Only the named client.',
    'expense_policy': 'Pre-approved',
    'expense_cap_minor': 1000,
    'no_show_fee_minor': 5000,
    'cancellation_terms': 'Before visit',
    'ends_on': '2030-01-21T00:00:00Z',
    'valid_until': '2030-01-11T00:00:00Z',
  };
  final record = <String, dynamic>{
    'id': request,
    'state': 'QUOTED',
    'purpose': 'Inspect the property',
    'scope': 'A complete inspection',
    'service': 'INSPECTION',
    'jurisdiction': 'NG',
    'currency': 'NGN',
    'conflict': 'CLEAR',
    'quotes': [proposal],
    'messages': [],
  };
  test(
    'Discard another request’s quote, draft revisions and non-waivable findings',
    () {
      for (final change in [
        {'request_id': work},
        {'state': 'DRAFT'},
        {'digest': 'truncated'},
      ]) {
        expect(
          () => IssuedProposal({...proposal, ...change}, request),
          throwsA(Problem.contract),
        );
      }
      expect(
        ConflictNotice({
          'id': quote,
          'request_id': request,
          'statement': 'Conflict detected.',
          'digest': 'b' * 64,
          'outcome': 'WAIVER_REQUIRED',
          'findings': [
            {'code': 'OTHER', 'detail': 'Conflict', 'waivable': false},
          ],
        }, request).waivable,
        isFalse,
      );
    },
  );
  for (final kind in [WorkspaceKind.business, WorkspaceKind.individual]) {
    test(
      'Quote preflight rejects changed terms and reads pending mandate without charging · $kind',
      () async {
        final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
        final api = Gateway('http://127.0.0.1:${server.port}');
        addTearDown(() => server.close(force: true));
        addTearDown(api.close);
        final company = kind == WorkspaceKind.business;
        final workspace = Workspace(
          id: work,
          title: 'Fixture',
          kind: kind,
          status: 'ACTIVE',
          role: company ? 'REPRESENTATIVE' : 'OWNER',
          verification: 'VERIFIED',
          membershipVersion: 2,
        );
        Session active(int version) => Session(
          accountId: work,
          id: request,
          accessToken: 'fixture-workspace',
          refreshToken: 'fixture',
          workspaceId: work,
          membershipVersion: version,
          expiresAt: DateTime.now().add(const Duration(minutes: 10)),
        );
        final root =
            '/api/v1/property-operations/${company ? "business" : "personal"}/professional-services';
        final intent = api.newRequestReference();
        final actions = <String>[];
        bool changed = false;
        server.listen((r) async {
          actions.add(r.uri.path);
          expect(r.headers.value('Authorization'), 'Bearer fixture-workspace');
          final res = r.response;
          res.headers.contentType = ContentType.json;
          if (r.method == 'GET') {
            expect(r.uri.path, '$root/requests/$request');
            res.write(
              jsonEncode({
                'data': {
                  ...record,
                  if (changed)
                    'quotes': [
                      {...proposal, 'digest': 'b' * 64},
                    ],
                },
              }),
            );
          } else {
            expect(r.uri.path, '$root/quotes/$quote/accept');
            expect(r.headers.value('Idempotency-Key'), intent);
            final body = jsonDecode(await utf8.decoder.bind(r).join());
            expect(body['digest'], proposal['digest']);
            res.write(
              jsonEncode({
                'data': {
                  'id': mandate,
                  'request_id': request,
                  'quote_id': quote,
                  'currency': 'NGN',
                  'fee_minor': 5000000,
                  'terms_digest': proposal['digest'],
                  'state': 'PENDING',
                },
              }),
            );
          }
          await res.close();
        });
        await expectLater(
          api.reviewRequest(active(1), workspace, request),
          throwsA(Problem.denied),
        );
        final item = await api.reviewRequest(active(2), workspace, request);
        Future<String> sign() => api.replyToRequest(
          active(2),
          workspace,
          item,
          ProposalAction.accept,
          {'name': 'Test Owner', 'capacity': 'Property owner'},
          intent,
          quote: item.quotes.single,
        );
        changed = true;
        await expectLater(sign(), throwsA(Problem.conflict));
        expect(actions.length, 2);
        changed = false;
        expect(await sign(), mandate);
        expect(actions.length, 4);
        expect(actions.last, '$root/quotes/$quote/accept');
      },
    );
  }
}
