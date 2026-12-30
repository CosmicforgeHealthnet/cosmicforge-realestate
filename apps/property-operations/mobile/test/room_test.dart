import 'package:cosmicforge_property_operations/src/gateway.dart';
import 'package:cosmicforge_property_operations/src/models.dart';
import 'package:flutter_test/flutter_test.dart';

void main() {
  final part = {
    'number': 2,
    'size_bytes': 2,
    'expires_at': '2035-09-10T00:00:00Z',
  };
  final pieces = {
    'part_count': 2,
    'part_size_bytes': 8,
    'received': [1],
    'expires_at': '2035-09-10T00:00:00Z',
    'next': [part],
  };
  test('resuming a document uploads only missing complete ranges', () {
    expect(RoomParts(pieces, 10).remaining.single['number'], 2);
    for (final update in [
      {
        'received': [2],
      },
      {'received': []},
      {
        'next': [
          {...part, 'number': 3},
        ],
      },
      {
        'next': [
          {...part, 'size_bytes': 8},
        ],
      },
    ]) {
      expect(
        () => RoomParts({...pieces, ...update}, 10),
        throwsA(Problem.contract),
      );
    }
    expect(
      () => RoomParts({...pieces, 'expires_at': '2024-01-01T00:00:00Z'}, 10),
      throwsA(Problem.conflict),
    );
  });
  test(
    'private and mixed-mandate documents are refused and quarantine locks downloads',
    () {
      const id = '0193bc5e-f780-7000-8000-000000000033',
          mandate = '0193bc5e-f780-7000-8000-000000000034';
      final doc = <String, dynamic>{
        'id': id,
        'mandate_id': mandate,
        'revision': 1,
        'version': 2,
        'media_id': id,
        'client_visible': true,
        'confidentiality': 'STANDARD',
        'state': 'PROVIDED',
        'required': true,
        'category': 'SURVEY',
        'label': 'Test survey',
        'size_bytes': 1024,
        'sha256': 'a' * 64,
      };
      expect(RoomDocument(doc, mandate).canOpen, isTrue);
      expect(
        RoomDocument({...doc, 'state': 'QUARANTINED'}, mandate).canOpen,
        isFalse,
      );
      expect(() => RoomDocument(doc, id), throwsA(Problem.contract));
      expect(
        () => RoomDocument({...doc, 'client_visible': false}, mandate),
        throwsA(Problem.contract),
      );
      expect(
        () => RoomDocument({...doc, 'confidentiality': 'PRIVATE'}, mandate),
        throwsA(Problem.contract),
      );
    },
  );
}
