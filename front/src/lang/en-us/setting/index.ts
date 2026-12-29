export default {
  'setting.brand.assets':
    'Images are stored with brand settings. Click Save to apply uploads or restore defaults.',
  'setting.brand.logo': 'Logo',
  'setting.brand.favicon': 'Favicon',
  'setting.brand.upload': 'Choose image',
  'setting.brand.reset': 'Restore default',
  'setting.brand.logoHelp':
    'PNG or JPG, up to 256 KB and 2048 pixels per side. Shown on the login page and sidebar.',
  'setting.brand.faviconHelp':
    'PNG or ICO, up to 64 KB. PNG dimensions: up to 512 pixels per side. Square icons recommended.',
  'setting.brand.imageError':
    'Unsupported image format or file too large. Choose an image within the limits.',
  'setting.brand.imageReadError':
    'Could not read the image. Please select it again.',
  'setting.brand.logoLocations': 'Login page and sidebar logo',
  'setting.brand.faviconLocation': 'Browser tab icon',
  'setting.brand.logoPreview': 'Logo preview',
  'setting.brand.faviconPreview': 'Favicon preview',

  'setting.brand': 'Branding',
  'setting.brand.productName': 'Product name',
  'setting.brand.loginDescription': 'Login page description',
  'setting.brand.nameHelp':
    'Shown on the login page, sidebar and browser tab. Up to 64 characters.',
  'setting.brand.descriptionHelp':
    'Shown above the login form. Optional, up to 256 characters.',

  'setting.brand.impact': 'Preview impact',
  'setting.brand.impactHelp':
    'Saving applies immediately on this page. Other open pages update on refresh.',
  'setting.brand.current': 'Current',
  'setting.brand.draft': 'After saving',
  'setting.brand.location': 'Location',
  'setting.brand.nameLocations':
    'Login page, sidebar, mobile menu, browser tab',
  'setting.brand.descriptionLocation': 'Login description',
  'setting.brand.empty': 'Not set',
  'setting.brand.nameInvalid':
    'Enter a product name of 1–64 characters without line breaks or control characters.',
  'setting.brand.descriptionInvalid':
    'The login description allows up to 256 characters.',
  'setting.brand.saved': 'Brand settings saved.',
  'setting.brand.saveError': 'Save failed. Please try again.',
  'setting.brand.loadError':
    'Settings could not be loaded. Reload before saving.',
  'setting.brand.retry': 'Reload',

  'setting.stopReview': 'Saving will close pending and active query orders.',
  'setting.index': 'Jump to',
  'setting.unsaved': 'Unsaved',
  'setting.leave': 'Leave this page and discard unsaved settings?',
  'setting.keepSecret': 'Keep existing value if the destination is unchanged',
  'setting.mail': 'Email',
  'setting.save.message': 'Save notifications',
  'setting.save.other': 'Save query and change settings',
  'setting.save.brand': 'Save branding',
  'setting.save.oidc': 'Save OIDC settings',
  'setting.saveFailed': 'Could not save. Your edits are still here. Try again.',
  'setting.saved': 'Saved',
  'setting.add': 'Add',
  'setting.start': 'Start time',
  'setting.end': 'End time',
  'setting.month': 'This month',
  'setting.cleanup.hint':
    'Only closed or rejected queries and terminal changes with no pending work are eligible. Related records are deleted permanently. Archived data is kept.',
  'setting.cleanup.checking': 'Checking records…',
  'setting.cleanup.failed': 'Preview failed. Close and retry.',
  'setting.cleanup.preview': '{matched} eligible, {skipped} skipped.',
  'setting.cleanup.result': 'Deleted {matched}, skipped {skipped}.',
  'setting.message.push': 'Notifications',
  'setting.message.hook.addr': 'Webhook URL',
  'setting.message.hook.key': 'Webhook secret',
  'setting.message.smtp': 'SMTP server',
  'setting.message.smtp.enabled': 'Use SSL',
  'setting.message.smtp.port': 'Port',
  'setting.message.smtp.user': 'Sender account',
  'setting.message.smtp.password': 'Sender password',
  'setting.message.smtp.test': 'Test recipient',
  'setting.message.hook.switch': 'Enable Webhook notifications',
  'setting.message.mail.switch': 'Enable email notifications',
  'setting.test.saved': 'Test saved settings',
  'setting.test.draft': 'Test draft',
  'setting.test.failed':
    'No test result received. Check your connection and retry.',
  'setting.adv': 'Queries and changes',
  'setting.adv.query.limit': 'Maximum rows per query',
  'setting.adv.query.export': 'Allow query exports',
  'setting.adv.query.mins': 'min',
  'setting.data.clear': 'Order cleanup',
  'setting.data.clear.tips':
    '{kind}, {range}: {summary} Permanently delete eligible orders and their records?',
  'setting.data.clear.order': 'Change orders',
  'setting.data.clear.query': 'Query orders',
  'setting.adv.production.tags.help':
    'Queries in these environments require review. Defaults to production and pre-production when empty.',
  'setting.adv.production.tags.tips': 'Environment tag',
  'setting.title': 'Settings',
  'setting.desc': 'Configuring Platform Parameters',

  'setting.adv.env': 'Environment',
  'setting.adv.domain': 'Push Domain',
  'setting.adv.env.tips': 'Environment name',
  'setting.adv.query.open': 'Enable Query audit',
  'setting.adv.query.expire': 'Query time',
  'setting.adv.order.manual': 'Manual execution',
  'setting.adv.order.manual.tips':
    'When on: the final approval only moves the order to "waiting to execute"; a human clicks Execute in the order detail',
  'setting.oidc.active': 'Currently enabled',
  'setting.oidc.inactive': 'Currently disabled',
  'setting.oidc.pending': 'Saved. Restart the API service to apply changes.',
  'setting.oidc.saved': 'Settings saved.',
  'setting.oidc.loadFailed': 'Unable to load OIDC provider settings.',
  'setting.oidc.saveFailed':
    'Unable to save. Check the configuration and retry.',
  'setting.oidc.title': 'Enterprise sign-in',
  'setting.oidc.enable': 'Enable OIDC login',
  'setting.oidc.autoLogin': 'Automatically start enterprise sign-in',
  'setting.oidc.autoLoginHint':
    'Verify sign-in and sign-out first. Home and protected links will start sign-in automatically. Use /#/login for manual sign-in.',
  'setting.oidc.name': 'Sign-in button label',
  'setting.oidc.issuerHint':
    'Use the HTTPS issuer, not the discovery document URL.',
  'setting.oidc.callback': 'Sign-in callback',
  'setting.oidc.logout': 'Post-logout redirect',
  'setting.oidc.backchannel': 'Back-channel logout',
  'setting.oidc.auth': 'Client authentication',
  'setting.oidc.scopes': 'Scopes',
  'setting.oidc.secretOk': 'Configured',
  'setting.oidc.secretMissing': 'Not configured',
  'setting.oidc.secretHint':
    'The secret is read only from OIDC_CLIENT_SECRET on the API service.',
  'setting.oidc.register': 'Register with your SSO provider',
  'setting.oidc.registerHint':
    'Register these exact URLs for the same OIDC application.',
  'setting.oidc.editHint':
    'Restart the API service to apply changes. Saving does not switch sign-in methods immediately.',
  'setting.oidc.needIssuer':
    'Set OIDC_ISSUER on the API service to the exact issuer before enabling.',
  'setting.oidc.invalidIssuer':
    'Enter the HTTPS issuer without a trailing slash, query, fragment, discovery or SDK path.',
  'setting.oidc.invalidCallback':
    'Enter an HTTPS origin followed by /sso/callback.',
  'setting.oidc.clientRequired': 'Enter a client ID.',
  'setting.oidc.deployment':
    'Managed by the deployment. Unset OIDC_ENABLE, disable OIDC in the configuration file and restart the API to edit here.',
  'setting.oidc.sso':
    'Another enterprise sign-in method is active. Disable it before managing OIDC.',
  'setting.oidc.no_local_admin':
    'Without a resident administrator, manage OIDC at deployment to avoid locking out the platform.',
  'setting.reset': 'Discard changes',
  'setting.oidc.draft': 'Saved as a disabled configuration.',
  'setting.oidc.restart': 'Restart required',
  'setting.adv.production.tags': 'Production audit tags',
};
