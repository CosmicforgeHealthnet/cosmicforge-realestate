import 'dart:convert';
import 'dart:typed_data';

import 'package:cosmicforge_property_operations/src/canonical_models.dart';
import 'package:cosmicforge_property_operations/src/company_review.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:cosmicforge_property_operations/src/session_controller.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';

const company = '0193bc5e-f780-7000-8000-000000000001';
const media = '0193bc5e-f780-7000-8000-000000000002';

class _ReviewSession extends SessionController {
  _ReviewSession(super.api);
  final responses = <Object?>[
    CompanyProfile(
      {
        'organisation_id': company,
        'version': 3,
        'state': 'KYB_PENDING',
        'name': 'Iroko Estates',
        'registered_name': 'Iroko Estates Ltd',
        'jurisdiction': 'NG',
        'registration_number': 'RC123',
      },
      {
        'case_id': '0193bc5e-f780-7000-8000-000000000003',
        'provider_status': 'DRAFT',
      },
    ),
    null,
    media,
    null,
    (id: media, status: 'READY', scan: 'PENDING'),
    (id: media, status: 'READY', scan: 'CLEAN'),
    true,
  ];

  @override
  Future<T?> canonicalRequest<T>(Future<T> Function(Session) action) async =>
      responses.removeAt(0) as T?;
}

void main() {
  for (final discard in [false, true]) {
    testWidgets(
      discard
          ? 'Discarding an interrupted certificate removes retry and attachment'
          : 'Certificate transfer and confirmation recover separately and require a clean scan',
      (tester) async {
        tester.view.physicalSize = const Size(540, 1600);
        tester.view.devicePixelRatio = 1;
        addTearDown(tester.view.resetPhysicalSize);
        addTearDown(tester.view.resetDevicePixelRatio);
        final gateway = Gateway('http://127.0.0.1:38091');
        final session = _ReviewSession(gateway);
        addTearDown(gateway.close);
        addTearDown(session.dispose);
        var picks = 0;
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: CompanyReview(
                source: const WorkspaceSource(
                  origin: Origin.business,
                  name: 'Iroko Estates',
                  role: 'Director',
                  verified: false,
                  organisationId: company,
                ),
                session: session,
                api: gateway,
                picking: (_) {},
                back: () {},
                chooseCertificate: (_, active) async {
                  picks++;
                  return ProofFile(
                    'review.pdf',
                    Uint8List.fromList(utf8.encode('%PDF-1.7 synthetic')),
                  );
                },
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        Future<void> tap(String text) async {
          await tester.tap(find.text(text));
          await tester.pumpAndSettle();
        }

        bool enabled(String text) =>
            tester
                .widget<FilledButton>(find.widgetWithText(FilledButton, text))
                .onPressed !=
            null;
        const submit = 'Submit company for review';
        await tap('Certificate of incorporation');
        expect(enabled(submit), false);
        if (discard) {
          await tap('Discard selection');
          expect(find.text('Retry certificate upload'), findsNothing);
          expect(find.text('Attach certificate'), findsNothing);
          expect(find.text('Certificate of incorporation'), findsOneWidget);
          return;
        }
        await tap('Retry certificate upload');
        expect(enabled(submit), false);
        expect(find.text('Retry certificate upload'), findsNothing);
        await tap('Retry upload confirmation');
        expect(picks, 1);
        expect(enabled('Attach certificate'), false);
        await tap('Check certificate status');
        expect(enabled('Attach certificate'), true);
        expect(enabled(submit), false);
        await tap('Attach certificate');
        expect(session.responses, isEmpty);
        expect(enabled(submit), true);
      },
    );
  }
}
