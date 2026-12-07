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

  'setting.title': 'Settings',
  'setting.desc': 'Configuring Platform Parameters',
  'setting.basic': 'Basic',
  'setting.message.push': 'Message Push',
  'setting.message.hook.addr': 'Dingding hook',
  'setting.message.hook.key': 'Dingding SecretKey',
  'setting.message.smtp': 'Email STMP',
  'setting.message.smtp.enabled': 'Enabled SSL port',
  'setting.message.smtp.port': 'SMTP port',
  'setting.message.smtp.user': 'SMTP user',
  'setting.message.smtp.password': 'SMTP password',
  'setting.message.smtp.test': 'Mail test receiver',
  'setting.message.hook.switch': 'Hook push switch',
  'setting.message.mail.switch': 'Email push switch',
  'setting.message.action.mail': 'Mail test',
  'setting.message.action.hook': 'Hook test',

  'setting.adv': 'Advanced Settings',
  'setting.adv.env': 'Environment',
  'setting.adv.domain': 'Push Domain',
  'setting.adv.env.tips': 'Environment name',
  'setting.adv.env.add': 'add env',
  'setting.adv.query.open': 'Enable Query audit',
  'setting.adv.query.limit': 'Query limit',
  'setting.adv.query.expire': 'Query time',
  'setting.adv.query.mins': 'mins',
  'setting.adv.query.export': 'Query Export',
  'setting.adv.order.manual': 'Manual execution',
  'setting.adv.order.manual.tips':
    'When on: the final approval only moves the order to "waiting to execute"; a human clicks Execute in the order detail',
  'setting.adv.query.register': 'Register',
  'setting.adv.query.closeai': 'OpenAI AK',
  'setting.adv.query.closeai.proxy': 'Proxy Server',

  'setting.data.clear': 'Data Clear',
  'setting.data.clear.tips': 'Are you sure to delete the work order?',
  'setting.data.clear.order': 'Order before',
  'setting.data.clear.query': 'Query before',
  'setting.data.clear.alert':
    '1. After the maximum Limit is set, the results of all query statements cannot exceed the Limit. <br><br>2. After the query audit switch is enabled, all queries must be approved by the administrator. Off can be independent query',
  'setting.ai.protocol': 'Protocol',
  'setting.ai.protocol.openai':
    'OpenAI compatible (OpenAI / Ollama / vLLM ...)',
  'setting.ai.protocol.deepseek':
    'DeepSeek (model: deepseek-flash or deepseek-v4-pro)',
  'setting.ai.protocol.anthropic': 'Anthropic Messages (Claude)',
  'setting.ai.protocol.responses':
    'OpenAI Responses (latest models, /v1/responses)',
  'setting.ai.base_url': 'Base URL',
  'setting.ai.proxy_url': 'Proxy url',
  'setting.ai.proxy_url.tips': 'HTTP Proxy Address',
  'setting.ai.base_url.tips':
    'Full URL including version path: .../v1 for OpenAI/Anthropic, https://api.deepseek.com for DeepSeek, http://127.0.0.1:11434/v1 for Ollama. http is limited to local or intranet addresses',
  'setting.ai.api_key': 'API_KEY',
  'setting.ai.api_key.tips': 'User custom OpenAI Api Key',
  'setting.ai.model': 'Custom Models',
  'setting.ai.model.tips':
    'e.g. gpt-5.6-terra (Responses) / deepseek-flash (DeepSeek) / claude-opus-5-5 (Claude)',
  'setting.ai.temperature': 'Temperature',
  'setting.ai.top': 'Top P',
  'setting.ai.max_tokens': 'Max Tokens',
  'setting.ai.presence_penalty': 'Presence Penalty',
  'setting.ai.frequency_penalty': 'Frequency Penalty',
  'setting.ai.advisor_prompt': 'SQL optimization prompts',
  'setting.ai.sql_gen_prompt': 'SQL generate prompts',
  'setting.ai.sql_agent_prompt': 'Mysql助手提示词',
  'setting.ai.mongo_advisor_prompt': 'MongoDB advisor prompt',
  'setting.ai.mongo_sql_gen_prompt': 'MongoDB generation prompt',
  'setting.ai.mongo_prompt.tips':
    'Applies to MongoDB sources only. Leave empty to use the built-in MongoDB template (empty filter / full scan / index aware)',
  'setting.adv.production.tags': 'Production audit tags',
  'setting.adv.production.tags.tips':
    'Enter production / pre-production environment tags',
  'setting.adv.production.tags.add': 'Add production tag',
  'setting.adv.production.tags.help':
    'When a source environment tag matches any value, queries fail closed to manual audit. Defaults: production / pre-production.',
};
