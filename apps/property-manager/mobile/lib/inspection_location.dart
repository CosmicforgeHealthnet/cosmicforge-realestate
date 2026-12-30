import 'package:flutter/material.dart';
import 'package:geolocator/geolocator.dart';
import 'gateway.dart';
import 'generated.dart';

typedef InspectionPosition = ({
  double lat,
  double lon,
  double accuracy,
  DateTime at,
});

Future<InspectionPosition> readPosition() async {
  if (!await Geolocator.isLocationServiceEnabled()) {
    throw StateError('unavailable');
  }
  var choice = await Geolocator.checkPermission();
  if (choice == LocationPermission.denied) {
    choice = await Geolocator.requestPermission();
  }
  if (![
    LocationPermission.whileInUse,
    LocationPermission.always,
  ].contains(choice)) {
    throw StateError('unavailable');
  }
  final fix = await Geolocator.getCurrentPosition(
    locationSettings: const LocationSettings(
      accuracy: LocationAccuracy.medium,
      timeLimit: Duration(seconds: 12),
    ),
  );
  return (
    lat: fix.latitude,
    lon: fix.longitude,
    accuracy: fix.accuracy,
    at: fix.timestamp,
  );
}

class InspectionConsent extends StatefulWidget {
  const InspectionConsent({
    super.key,
    required this.busy,
    required this.start,
    this.locate = readPosition,
  });
  final bool busy;
  final Future<InspectionPosition> Function() locate;
  final void Function(String, P081Body) start;
  @override
  State<InspectionConsent> createState() => _ConsentState();
}

class _ConsentState extends State<InspectionConsent> {
  InspectionPosition? fix;
  String request = intent();
  bool checking = false;
  String? info;
  void reset([String? error]) {
    setState(() {
      fix = null;
      request = intent();
      info = error;
      checking = false;
    });
  }

  Future<void> locate() async {
    if (checking || widget.busy) return;
    setState(() {
      checking = true;
      info = null;
    });
    try {
      final value = await widget.locate();
      if (!value.lat.isFinite ||
          !value.lon.isFinite ||
          value.lat.abs() > 90 ||
          value.lon.abs() > 180 ||
          !value.accuracy.isFinite) {
        throw StateError('invalid');
      }
      if (mounted) {
        setState(() {
          fix = value;
          checking = false;
          request = intent();
        });
      }
    } catch (_) {
      if (mounted) reset('Location unavailable. Try again or open without it.');
    }
  }

  @override
  Widget build(BuildContext context) {
    final disabled = checking || widget.busy;
    final location = fix;
    return Column(
      children: [
        const Text(
          'Location is optional. Your position is saved once with this inspection only if you open it with location.',
        ),
        if (info != null) Semantics(liveRegion: true, child: Text(info!)),
        if (location != null)
          Semantics(
            liveRegion: true,
            child: Text(
              'Location ready · accuracy about ${location.accuracy.ceil()} m',
            ),
          ),
        FilledButton(
          onPressed: disabled
              ? null
              : () {
                  if (location != null &&
                      DateTime.now().difference(location.at).inSeconds > 120) {
                    reset(
                      'Location expired. Take a new reading or open without it.',
                    );
                    return;
                  }
                  widget.start(
                    request,
                    P081Body({
                      'location_consented': location != null,
                      if (location != null) ...{
                        'latitude': location.lat,
                        'longitude': location.lon,
                      },
                    }),
                  );
                },
          child: Text(
            location == null
                ? 'Open checklist without location'
                : 'Open checklist with location',
          ),
        ),
        TextButton.icon(
          icon: const Icon(Icons.location_on_outlined),
          label: Text(
            checking
                ? 'Locating…'
                : location == null
                ? 'Use my location once'
                : 'Remove location',
          ),
          onPressed: disabled
              ? null
              : location == null
              ? locate
              : () => reset(),
        ),
      ],
    );
  }
}
