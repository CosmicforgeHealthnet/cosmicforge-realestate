import 'dart:convert';
import 'package:crypto/crypto.dart';
import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  const id = '0193bc5e-f780-7000-8000-000000000033',
      mandate = '0193bc5e-f780-7000-8000-000000000034';
  String hash(String data) => sha256.convert(utf8.encode(data)).toString();
  final content = jsonEncode({
    'title': 'Condition survey',
    'mandate': {'id': mandate},
    'body': {
      'methodology': 'Inspection',
      'summary': 'Visible surface',
      'conclusion': 'No damage seen',
      'limitations': 'External only',
      'reliance': 'Client only',
    },
  });
  final manifest = jsonEncode({
    'report_id': id,
    'mandate_id': mandate,
    'revision': 1,
    'content_sha256': hash(content),
    'attachments': [],
  });
  final raw = <String, dynamic>{
    'id': id,
    'mandate_id': mandate,
    'revision': 1,
    'content': content,
    'manifest': manifest,
    'manifest_digest': hash(manifest),
    'title': 'Condition survey',
    'kind': 'SURVEY',
    'state': 'SIGNED',
    'delivered_at': '2026-03-10T09:00:00Z',
    'signatures': [
      {'report_id': id, 'manifest_digest': hash(manifest)},
    ],
    'integrity': {
      'current': true,
      'content_intact': true,
      'manifest_intact': true,
      'signatures_valid': true,
    },
  };
  final row = DeliveredRow(raw);
  test(
    'receipt binds the signed content and manifest to the delivered revision',
    () {
      expect(DeliveredReport(raw, row).current, isTrue);
      for (final override in [
        {'state': 'WITHDRAWN'},
        {'signatures': []},
        {'content': content.replaceFirst('No damage', 'Damage')},
        {'manifest': ' $manifest'},
        {'integrity': null},
      ]) {
        expect(DeliveredReport({...raw, ...override}, row).current, isFalse);
      }
    },
  );
  test('another mandate, revision or private review is refused', () {
    expect(
      () => DeliveredReport({...raw, 'revision': 2}, row),
      throwsA(Problem.conflict),
    );
    expect(
      () => DeliveredReport({...raw, 'mandate_id': id}, row),
      throwsA(Problem.conflict),
    );
    expect(
      () => DeliveredReport({
        ...raw,
        'reviews': [
          {'report_id': id, 'side': 'INTERNAL'},
        ],
      }, row),
      throwsA(Problem.contract),
    );
  });
}
