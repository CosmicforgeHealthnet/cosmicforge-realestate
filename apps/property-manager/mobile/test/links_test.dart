import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/gateway.dart';

void main() {
  setUp(() => FlutterSecureStorage.setMockInitialValues({}));
  testWidgets(
    'no sharing before review, version and consent come from this request',
    (tester) async {
      const id = '00000000-0000-4000-8000-000000000022';
      int writes = 0;
      final g = Gateway(
        transport: MockClient((req) async {
          expect(req.headers['Authorization'], 'Bearer fixture');
          http.Response data(Object value) =>
              http.Response(jsonEncode({'data': value}), 200);
          if (req.url.path.endsWith('ownesto-id')) {
            return data({
              'product': 'property-manager',
              'status': 'ASSIGNED',
              'ownesto_id': 'A2B3C4D5E6',
              'can_link': true,
            });
          }
          if (req.url.path.endsWith('/link-requests')) {
            return data([
              {
                'id': id,
                'version': 9,
                'consent_hash': 'from-request',
                'direction': 'INCOMING',
                'product': 'marketplace',
                'purpose': 'My profile',
                'scopes': ['profile.basic'],
                'expires_at': '2027-01-01T10:00:00Z',
                'state': writes == 0 ? 'PENDING' : 'APPROVED',
              },
            ]);
          }
          expect(req.url.path, endsWith('/link-requests/$id/approve'));
          expect(jsonDecode(req.body), {
            'version': 9,
            'consent_hash': 'from-request',
          });
          expect(req.headers['Idempotency-Key'], isNotEmpty);
          writes++;
          return data({});
        }),
      );
      await g.remember({
        'access_token': 'fixture',
        'refresh_token': 'fixture',
        'access_token_expires_at': DateTime.now()
            .toUtc()
            .add(const Duration(minutes: 10))
            .toIso8601String(),
      });
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: SingleChildScrollView(child: Connections(g))),
        ),
      );
      Future<void> tap(String text) async {
        final target = find.text(text);
        await tester.ensureVisible(target);
        await tester.pumpAndSettle();
        await tester.tap(target);
        await tester.pumpAndSettle();
      }

      await tap('Ownesto ID & linked accounts');
      expect(find.text('Basic profile'), findsOneWidget);
      await tap('Approve sharing');
      await tap('Go back');
      expect(writes, 0);
      await tap('Approve sharing');
      await tap('Confirm');
      expect(writes, 1);
      expect(find.text('Approved'), findsOneWidget);
    },
  );
}
