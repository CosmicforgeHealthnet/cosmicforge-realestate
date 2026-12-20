import 'dart:io';

String fixture(String key) {
  final value = Platform.environment['PO_MOBILE_FIXTURE_$key'];
  if (value == null || value.isEmpty) {
    throw StateError('Missing disposable fixture input $key');
  }
  return value;
}

Future<void> transition(String name) async {
  final barrier = Directory(fixture('CHECKPOINTS'));
  if (!barrier.isAbsolute ||
      !barrier.path.endsWith('${Platform.pathSeparator}mobile-checkpoints') ||
      !await barrier.exists()) {
    throw StateError('Expected the disposable mobile checkpoints folder.');
  }
  final marker = File.fromUri(barrier.uri.resolve(name));
  await marker.create(exclusive: true);
  final done = File.fromUri(barrier.uri.resolve('$name.done'));
  final timer = Stopwatch()..start();
  while (!await done.exists()) {
    if (timer.elapsed > const Duration(seconds: 30)) {
      throw StateError('Timed out waiting for a membership transition.');
    }
    await Future<void>.delayed(const Duration(milliseconds: 100));
  }
}
