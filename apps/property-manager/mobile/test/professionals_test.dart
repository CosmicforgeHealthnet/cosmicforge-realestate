import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';
import 'package:property_manager/gateway.dart';

void main() {
  test('a professional quote omits authority and needs a current offering', () {
    final data = <String, dynamic>{
      'id': 't',
      'service': 'SURVEY',
      'jurisdictions': ['NG-LA'],
      'accepting': true,
      'published_version': 1,
      'authority_reference': 'foreign',
    };
    P220Body ask(Json changes) => quoteInput(
      P287Result(data),
      P287Result({...data, ...changes}),
      'Ada Ellis',
      'NG-LA',
      'NGN',
      'Condition survey',
      'Inspect water damage',
    );
    expect(
      ask({}).data.keys,
      unorderedEquals([
        'offering_id',
        'service',
        'requester_name',
        'jurisdiction',
        'currency',
        'purpose',
        'scope',
      ]),
    );
    for (final c in [
      {'published_version': 2},
      {'service': 'OTHER'},
      {'accepting': false},
      {'id': 'z'},
      {
        'jurisdictions': ['NG-AB'],
      },
    ]) {
      expect(() => ask(c), throwsA(isA<GatewayError>()));
    }
  });
  test('only current intact signed reports can be acknowledged', () {
    final facts = {
      'current': true,
      'signatures_valid': true,
      'manifest_intact': true,
      'content_intact': true,
    };
    bool accepts(Json facts) => verifiedCopy(
      P215Result({
        'manifest_digest': 'd',
        'state': 'SIGNED',
        'integrity': facts,
      }),
    );
    expect(accepts(facts), isTrue);
    for (final key in facts.keys) {
      expect(accepts({...facts, key: false}), isFalse);
    }
  });
}
