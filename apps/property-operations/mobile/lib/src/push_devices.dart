import 'package:flutter/material.dart';

import 'gateway.dart';
import 'session_controller.dart';

class PushDeviceSheet extends StatefulWidget {
  const PushDeviceSheet({super.key, required this.session, required this.api});
  final SessionController session;
  final Gateway api;
  @override
  State<PushDeviceSheet> createState() => _DeviceState();
}

class _DeviceState extends State<PushDeviceSheet> {
  List<PushDevice>? devices;
  String? notice, error;
  bool busy = true;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      await widget.session.waitUntilIdle();
      if (mounted) await load();
    });
  }

  Future<void> load([PushDevice? removal]) async {
    if (widget.session.busy) return;
    setState(() {
      busy = true;
      notice = error = null;
    });
    if (removal != null) {
      final success = await widget.session.canonicalRequest(
        (s) => widget.api.revokeDevice(s, removal),
      );
      if (!mounted) return;
      if (success == true) {
        notice = 'Push delivery stopped for the selected registration.';
      } else {
        error =
            widget.session.problem?.message ??
            'Removal could not be confirmed. Check the latest registration.';
      }
    }
    final rows = await widget.session.canonicalRequest(widget.api.pushDevices);
    if (!mounted) return;
    setState(() {
      devices = rows;
      if (rows == null) {
        error ??=
            widget.session.problem?.message ?? 'Unable to load registrations.';
      }
      busy = false;
    });
  }

  Future<void> confirm(PushDevice device) async {
    final accepted = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text('Stop alerts on ${device.label}?'),
        content: const Text(
          'To receive push alerts there again, you will need to register that device.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep alerts'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Confirm removal'),
          ),
        ],
      ),
    );
    if (accepted == true && mounted) await load(device);
  }

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final locale = MaterialLocalizations.of(context);
    String date(String text) {
      final local = DateTime.parse(text).toLocal();
      return '${locale.formatMediumDate(local)} · ${locale.formatTimeOfDay(TimeOfDay.fromDateTime(local), alwaysUse24HourFormat: MediaQuery.alwaysUse24HourFormatOf(context))}';
    }

    return SafeArea(
      child: FractionallySizedBox(
        heightFactor: .82,
        child: ListView(
          padding: const EdgeInsets.all(24),
          children: [
            Row(
              children: [
                Expanded(
                  child: Text(
                    'Push devices',
                    style: theme.textTheme.headlineSmall,
                  ),
                ),
                IconButton(
                  onPressed: () => Navigator.pop(context),
                  icon: const Icon(Icons.close),
                  tooltip: 'Close devices',
                ),
              ],
            ),
            const Text(
              'These devices are registered for your personal account. Stopping push alerts leaves sign-in and other delivery channels unchanged.',
            ),
            const SizedBox(height: 16),
            if (busy) const LinearProgressIndicator(),
            if (notice != null)
              Semantics(liveRegion: true, child: Text(notice!)),
            if (error != null)
              Semantics(
                liveRegion: true,
                child: Text(
                  error!,
                  style: TextStyle(color: theme.colorScheme.error),
                ),
              ),
            if (devices?.isEmpty == true) const Text('No active push devices.'),
            for (final device in devices ?? <PushDevice>[]) ...[
              const Divider(height: 28),
              Text(device.label, style: theme.textTheme.titleMedium),
              Text('Registered ${date(device.created)}'),
              Text('Last seen ${date(device.lastSeen)}'),
              if (device.version != null) Text('App version ${device.version}'),
              OutlinedButton(
                onPressed: busy ? null : () => confirm(device),
                child: const Text('Stop push alerts'),
              ),
            ],
            const SizedBox(height: 16),
            TextButton(
              onPressed: busy ? null : () => load(),
              child: const Text('Refresh devices'),
            ),
          ],
        ),
      ),
    );
  }
}
