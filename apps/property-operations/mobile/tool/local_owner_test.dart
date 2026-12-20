/// Opt-in local test. Requires the disposable real Notification runner.
library;

import 'dart:io';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';

String fixture(String key) {
  final value = Platform.environment['PO_MOBILE_FIXTURE_$key'];
  if (value == null || value.isEmpty) {
    throw StateError('Missing Owner fixture input $key');
  }
  return value;
}

void main() {
  test(
    'Owner email-confirmed MFA session enrolls without privileges',
    () async {
      final origin = Uri.tryParse(fixture('URL'));
      final email = fixture('EMAIL');
      if (origin == null ||
          origin.scheme != 'http' ||
          origin.host != '127.0.0.1' ||
          !origin.hasPort ||
          origin.userInfo.isNotEmpty ||
          origin.path.isNotEmpty ||
          origin.hasQuery ||
          origin.hasFragment ||
          !email.endsWith('@fixture.invalid') ||
          fixture('ORIGIN') != 'OWNER') {
        throw StateError('The disposable loopback Owner fixture is required.');
      }
      final api = Gateway(origin.origin);
      addTearDown(api.close);
      debugPrint('PO_OWNER_PHASE login');
      final login = await api.signIn(Origin.owner, email, fixture('PASSWORD'));
      debugPrint('PO_OWNER_PHASE mfa');
      expect(login, isA<Challenge>());
      final proof = await api.verify(
        login as Challenge,
        fixture('METHOD'),
        fixture('CODE'),
      );
      debugPrint('PO_OWNER_PHASE exchange');
      var session = await api.exchange(proof, createAccount: true);
      var ended = false;
      addTearDown(() async {
        if (!ended) await api.logout(session);
      });
      debugPrint('PO_OWNER_PHASE account');
      expect((await api.account(session)).origins, {Origin.owner});
      expect(session.workspaceId, isNull);
      expect(await api.workspaces(session), isEmpty);
      debugPrint('PO_OWNER_PHASE rotate');
      session = await api.refresh(session);
      expect(session.workspaceId, isNull);
      expect(await api.workspaces(session), isEmpty);
      debugPrint('PO_OWNER_PHASE logout');
      await api.logout(session);
      ended = true;
      debugPrint('PO_OWNER_PHASE revocation');
      await expectLater(
        api.account(session),
        throwsA(anyOf(Problem.revoked, Problem.expired, Problem.denied)),
      );
    },
  );
}
