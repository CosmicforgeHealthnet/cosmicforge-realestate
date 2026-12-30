import 'package:flutter_test/flutter_test.dart';
import 'package:property_manager/main.dart';
import 'package:property_manager/generated.dart';

void main() {
  test('zero and unknown are distinct even for completion ratios', () {
    String show(num? v, String status) => metricText(
      P166ResultMetricsItem({'status': status, 'value': v, 'unit': 'ratio'}),
    );
    expect(show(0, 'UNKNOWN'), 'Unavailable');
    expect(show(null, 'MEASURED'), 'Unavailable');
    expect(show(0, 'MEASURED'), '0.0%');
    expect(show(0.75, 'MEASURED'), '75.0%');
  });
}
