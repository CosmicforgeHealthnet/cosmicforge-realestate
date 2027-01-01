import 'dart:convert';
import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'sale_test.dart' show account, record, id, property, personal, checkId;

void main() {
  test(
    'Manager search keeps public reads anonymous and consent is bound to the reviewed fee and appointment version',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final client = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(client.close);
      addTearDown(() => server.close(force: true));
      const directory = '/api/v1/property-manager/directory',
          owner = '/api/v1/owner',
          rule = {
            'model': 'FIXED_PER_UNIT',
            'currency': 'NGN',
            'interval': 'MONTHLY',
            'unit_amount_minor': 1200000,
          },
          scope = {
            'region_code': 'NG-LA',
            'service_code': 'LONG_LET_MANAGEMENT',
            'property_category': 'RESIDENTIAL',
          },
          person = {
            'profile_id': id,
            'profile_version_id': checkId,
            'display_name': 'Ikeja Lettings',
            'bio': 'Residential care',
            'years_experience': 7,
            'emergency_coverage': false,
          },
          book = {
            'price_book_id': record,
            'price_book_version_id': checkId,
            'currency': 'NGN',
            'region_code': 'NG-LA',
            'version': {
              'id': checkId,
              'state': 'PUBLISHED',
              'number': 1,
              'effective_from': '2026-07-01T10:00:00Z',
              'rule': rule,
            },
          },
          pack = {
            ...scope,
            'package_id': record,
            'name': 'Residential care',
            'price_books': [book],
          },
          quote = {
            'profile_id': id,
            'price_book_id': record,
            'price_book_version_id': checkId,
            'id': record,
            'package_id': record,
            'scope_digest': 'fixture-limit',
            'scope': [
              {
                ...scope,
                'property_id': property,
                'unit_ids': [property],
              },
            ],
            'unit_count': 1,
            'addons': [],
            ...rule,
            'gross_minor': 1200000,
            'tax_minor': 0,
            'total_minor': 1200000,
            'estimated': false,
            'lines': [
              {
                'quantity': 1,
                'unit_amount_minor': 1200000,
                'amount_minor': 1200000,
              },
            ],
            'billing_start': '2028-01-02',
            'term_months': 12,
            'state': 'LOCKED',
            'expires_at': '2035-09-10T09:30:00Z',
          },
          appt = {
            'profile_id': id,
            'quote_id': record,
            'id': checkId,
            'state': 'REQUESTED',
            'quote': quote,
            'version': 1,
            'expires_at': '2035-09-10T09:30:00Z',
          };
      int writes = 0, publicReads = 0;
      server.listen((r) async {
        final path = r.uri.path, token = r.headers.value('Authorization');
        final body = await utf8.decoder.bind(r).join();
        Object? answer;

        if (path.endsWith('/switch')) {
          expect(token, 'Bearer test-account');
          answer = {
            'session_id': record,
            'access_token': 'scope',
            'access_token_expires_at': DateTime.now()
                .toUtc()
                .add(const Duration(minutes: 10))
                .toIso8601String(),
            'workspace': {
              'id': id,
              'kind': 'INDIVIDUAL',
              'name': 'Personal',
              'role': 'OWNER',
              'membership_version': 1,
            },
          };
        } else if (path.endsWith('/origin-access')) {
          expect(token, 'Bearer test-account');
          answer = {'origin': 'OWNER', 'access_token': 'fixture'};
        } else if (path.startsWith(directory)) {
          expect(token, isNull);
          publicReads++;
          answer = switch (path) {
            directory => {
              'items': [person],
            },
            '$directory/$id' => person,
            '$directory/$id/packages' => {
              'items': [pack],
            },
            '$directory/$id/availability' => {
              'items': [
                {...scope, 'units_available': 2},
              ],
            },
            _ => null,
          };
        } else {
          expect(token, 'Bearer fixture');
          if (r.method != 'GET') {
            writes++;
            expect(r.headers.value('Idempotency-Key'), isNotEmpty);
            final input = jsonDecode(body);
            if (path == '$owner/manager-quotes') {
              expect(input['expected_price_book_version_id'], checkId);
              expect(input['property_id'], property);
              answer = quote;
            } else if (path == '$owner/manager-appointments') {
              expect(input, {'quote_id': record});
              answer = appt;
            } else if (path == '$owner/manager-appointments/$checkId/cancel') {
              expect(input, {'reason': 'Release capacity'});
              answer = {...appt, 'state': 'CANCELLED', 'version': 2};
            }
          } else {
            answer = switch (path) {
              '$owner/managers/search' => {
                'items': [person],
              },
              '$owner/managers/$id' => person,
              '$owner/manager-quotes/$record' => quote,
              '$owner/manager-appointments/$checkId' => appt,
              _ => null,
            };
          }
        }
        expect(answer, isNotNull);
        r.response.headers.contentType = ContentType.json;
        r.response.write(jsonEncode({'data': answer}));
        await r.response.close();
      });
      for (final published in [true, false]) {
        final result = await client.findManagers(account, personal, {
          'region_code': 'NG-LA',
        }, published: published);
        expect(result.items.single['profile_id'], id);
        expect(
          await client.viewManager(account, personal, id, published: published),
          person,
        );
      }
      expect(
        (await client.managerCatalogue(
          id,
          capacity: true,
        )).single['units_available'],
        2,
      );
      expect((await client.managerCatalogue(id)).single, pack);
      expect(publicReads, 4);
      final reviewed = await client.lockManagerQuote(
        account,
        personal,
        client.newIntent(),
        profile: id,
        property: property,
        book: book,
        units: [],
        extras: [],
        start: DateTime(2028, 1, 2),
        months: 12,
      );
      expect(reviewed, quote);
      await expectLater(
        client.requestManager(account, personal, {
          ...reviewed,
          'expires_at': '2035-09-10T09:30:00.000001Z',
        }, client.newIntent()),
        throwsA(Problem.conflict),
      );
      reviewed['expires_at'] = '2035-09-10T09:30:00.000000900Z';
      for (final field in [
        'scope_digest',
        'profile_id',
        'currency',
        'total_minor',
        'price_book_version_id',
      ]) {
        await expectLater(
          client.requestManager(account, personal, {
            ...reviewed,
            field: 'changed',
          }, client.newIntent()),
          throwsA(Problem.conflict),
        );
      }
      expect(writes, 1);
      final requested = await client.requestManager(
        account,
        personal,
        reviewed,
        client.newIntent(),
      );
      expect(requested, appt);
      await expectLater(
        client.cancelManager(
          account,
          personal,
          {...requested, 'version': 2},
          'Stale',
          client.newIntent(),
        ),
        throwsA(Problem.conflict),
      );
      expect(writes, 2);
      final ended = await client.cancelManager(
        account,
        personal,
        requested,
        'Release capacity',
        client.newIntent(),
      );
      expect(ended['state'], 'CANCELLED');
      expect(writes, 3);
    },
  );
}
