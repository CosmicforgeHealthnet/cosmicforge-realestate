import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';

import 'package:cosmicforge_property_operations/src/inventory_types.dart';

void main() {
  test('Only legal parents can hold inventory and membership is distinct', () {
    expect(inventoryTypes.length, 14);
    expect(stockParent('DEVELOPMENT_PHASE', 'PORTFOLIO'), isFalse);
    expect(stockParent('PROPERTY', 'PORTFOLIO'), isTrue);
    expect(stockParent('UNIT', 'FLOOR'), isTrue);
    expect(stockParent('ROOM_TYPE', 'FLOOR'), isFalse);
    expect(stockNested('ROOM_TYPE', 'PROPERTY'), isTrue);
    expect(stockNested('ROOM', 'UNIT'), isFalse);
    for (final k in inventoryTypes.keys) {
      expect(stockParent('ASSET', k), isTrue);
    }
  });
  test(
    'Inventory drafts use the company branch, reject a stale edit and isolate company records',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        api.close();
        await server.close(force: true);
      });
      final s = FakeApi().session(), w = workspace(business);
      var org = personal, version = 1, writes = 0, deny = false;
      final tower = <String, dynamic>{
        'id': office,
        'branch_id': business,
        'property_id': office,
        'kind': 'PROPERTY',
        'version': 2,
        'tree_version': 1,
        'name': 'Tower',
        'code': 'T1',
        'currency': 'NGN',
        'timezone': 'Africa/Lagos',
        'state': 'ACTIVE',
        'verification': {'status': 'VERIFIED'},
        'attributes': {},
      };
      var unit = <String, dynamic>{};
      server.listen((req) async {
        final path = req.uri.path;
        final res = req.response;
        res.headers.contentType = ContentType.json;
        void reply(Object v) => res.write(jsonEncode({'data': v}));
        if (path.endsWith('/workspaces/origins')) {
          reply({
            'items': [
              {
                'name': w.title,
                'role': w.role,
                'origin': 'BUSINESS',
                'organisation_id': personal,
                'verified': true,
                'workspace_id': w.id,
              },
            ],
          });
        } else if (path.endsWith('/origin-access')) {
          reply({
            'origin': 'BUSINESS',
            'organisation_id': personal,
            'access_token': 'fixture-company',
          });
        } else {
          expect(req.headers.value('Authorization'), 'Bearer fixture-company');
          if (path.endsWith('/staff/me')) {
            reply({
              'account_id': account,
              'role_name': 'Representative',
              'status': 'ACTIVE',
              'grants': [
                for (final cap in [
                  'structure:read',
                  'property:read',
                  'structure:write',
                ])
                  {
                    'capability': cap,
                    'scope_id': personal,
                    'scope_kind': 'COMPANY',
                    'effective_at': '2025-01-01T00:00:00Z',
                    'inherit': true,
                    'deny': deny && cap.endsWith('write'),
                    'require_mfa': false,
                  },
              ],
            });
          } else if (path.endsWith('/properties/$office')) {
            reply({...tower, 'organisation_id': org});
          } else if (path.endsWith('/properties/$office/units')) {
            if (req.method == 'GET') {
              reply({
                'items': [unit],
                'offset': 0,
                'limit': 20,
              });
            } else {
              writes++;
              expect(req.method, 'POST');
              expect(req.headers.value('idempotency-key'), isNotNull);
              final body = jsonDecode(await utf8.decoder.bind(req).join());
              expect(body['parent_id'], office);
              unit = {
                ...tower,
                ...body,
                'id': home,
                'version': version,
                'state': 'DRAFT',
                'organisation_id': org,
                'kind': 'UNIT',
                'parents': [
                  {
                    'edge_id': sessionId,
                    'relation': 'CONTAINS',
                    'parent_id': office,
                  },
                ],
              };
              res.statusCode = 201;
              reply(unit);
            }
          } else if (path.endsWith('/units/$home')) {
            if (req.method == 'PATCH') {
              final body = jsonDecode(await utf8.decoder.bind(req).join());
              expect(body.containsKey('attributes'), isFalse);
              writes++;
              version++;
              unit['name'] = body['name'];
            }
            reply({...unit, 'version': version});
          } else if (path.endsWith('/$home/history')) {
            reply({
              'items': [
                {
                  'actor_id': account,
                  'id': sessionId,
                  'operation': 'UPDATED',
                  'created_at': '2026-01-01T12:00:00Z',
                },
              ],
              'offset': 0,
              'limit': 20,
            });
          } else {
            fail(path);
          }
        }
        await res.close();
      });
      final property = await api.stockRecord(s, w, 'PROPERTY', office);
      final n = await api.saveStock(
        s,
        w,
        'UNIT',
        name: 'Suite',
        code: 'U1',
        parent: property,
        inside: true,
        intent: api.newIntent(),
        attributes: {'beds': 2},
      );
      expect(
        (await api.stockIndex(s, w, 'UNIT', owner: office)).single.id,
        n.id,
      );
      Future<StockNode> rename() => api.saveStock(
        s,
        w,
        'UNIT',
        name: 'Lagoon',
        code: 'U1',
        before: n,
        intent: api.newIntent(),
        reason: 'Correct name',
      );
      expect((await rename()).attributes['beds'], 2);
      await expectLater(rename(), throwsA(Problem.conflict));
      expect(
        (await api.stockHistory(s, w, n, 0)).single['operation'],
        'UPDATED',
      );
      org = business;
      await expectLater(
        api.stockRecord(s, w, 'PROPERTY', office),
        throwsA(Problem.contract),
      );
      org = personal;
      deny = true;
      await expectLater(
        api.saveStock(
          s,
          w,
          'UNIT',
          name: 'Suite',
          code: 'U1',
          parent: property,
          inside: true,
          intent: api.newIntent(),
        ),
        throwsA(Problem.denied),
      );
      expect(writes, 2);
    },
  );
}
