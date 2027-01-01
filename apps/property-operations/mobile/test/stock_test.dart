import 'dart:convert';
import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';
import 'support/fake_api.dart';

void main() {
  test(
    'Company inventory verifies source, scope, visible totals and child filters',
    () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final api = Gateway('http://127.0.0.1:${server.port}');
      addTearDown(() async {
        api.close();
        await server.close(force: true);
      });
      final session = FakeApi().session(business);
      const record = PropertyDetails(
        id: office,
        title: 'Office',
        status: 'ACTIVE',
        timezone: 'Africa/Lagos',
        version: 1,
        kind: WorkspaceKind.business,
        sourceId: home,
      );
      var invalid = '';
      server.listen((req) async {
        expect(req.method, 'GET');
        expect(
          req.headers.value('Authorization'),
          'Bearer ${session.accessToken}',
        );
        final group = StockGroup.values.firstWhere(
          (g) => req.uri.pathSegments.last == g.path,
        );
        final summary = group == StockGroup.summary;
        expect(
          req.uri.path,
          '/api/v1/property-operations/business/${summary ? "inventory-nodes" : "properties"}/$office/${group.path}',
        );
        if (!summary) {
          expect(req.uri.queryParameters, {
            'offset': '50',
            'limit': '50',
            'q': 'Suite',
            'state': 'ACTIVE',
            'branch_id': business,
          });
        }
        req.response.headers.contentType = ContentType.json;
        req.response.headers.add(
          'X-Canonical-Property-Id',
          invalid == 'header' ? home : office,
        );
        final ref = invalid == 'wrong root' ? office : home;
        req.response.write(
          jsonEncode({
            'data': summary
                ? {
                    'root_id': ref,
                    'visible_count': invalid == 'count' ? 2 : 1,
                    'counts_by_kind': {'PROPERTY': 1},
                    'active_counts_by_kind': {'PROPERTY': 1},
                    'counts_by_state': {'ACTIVE': 1},
                  }
                : {
                    'limit': 50,
                    'offset': 50,
                    'items': [
                      {
                        'id': personal,
                        'kind': group.kind,
                        'name': 'Suite',
                        'property_id': ref,
                        'branch_id': business,
                        'version': 1,
                        'state': 'ACTIVE',
                      },
                    ],
                  },
          }),
        );
        await req.response.close();
      });
      Future<StockReport> read(StockGroup g) => g == StockGroup.summary
          ? api.stock(session, record, g)
          : api.stock(
              session,
              record,
              g,
              query: 'Suite',
              offset: 50,
              state: 'ACTIVE',
              branch: business,
            );
      for (final g in StockGroup.values) {
        invalid = '';
        final v = await read(g);
        if (g == StockGroup.summary) {
          expect(v.visible, 1);
        } else {
          expect(v.items.single.kind, g.kind);
        }
        for (final fail in [
          'header',
          'wrong root',
          if (g == StockGroup.summary) 'count',
        ]) {
          invalid = fail;
          await expectLater(read(g), throwsA(Problem.contract));
        }
      }
      await expectLater(
        api.stock(session, record, StockGroup.rooms, offset: -1),
        throwsA(Problem.invalid),
      );
    },
  );
}
