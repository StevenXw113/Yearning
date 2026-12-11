import { describe, expect, it } from 'vitest';
import { mount } from '@vue/test-utils';
import i18n from '@/lang';
import AuditEvidence from '../auditEvidence.vue';

describe('audit evidence', () => {
  it('preserves UNKNOWN and renders metadata as escaped, collapsed text', async () => {
    const wrapper = mount(AuditEvidence, {
      props: {
        findings: [
          {
            rule_id: 'mongo.collection.exists',
            version: 'mongo.runtime.v1',
            category: 'structure',
            status: 'UNKNOWN',
            action: 'DENY',
            message: 'Permission denied',
            reason: 'PERMISSION_DENIED',
          },
        ],
        plan: { final_metadata: [{ name: '<script>alert(1)</script>' }] },
      },
      global: { plugins: [i18n] },
    });
    expect(wrapper.find('details').attributes('open')).toBeUndefined();
    expect(wrapper.find('summary').text()).toContain('审核证据');
    expect(wrapper.text()).toContain('UNKNOWN');
    expect(wrapper.text()).toContain('DENY');
    expect(wrapper.text()).toContain('PERMISSION_DENIED');
    expect(wrapper.find('pre').text()).toContain('final_metadata');
    expect(wrapper.find('script').exists()).toBe(false);
    expect(wrapper.find('pre').text()).toContain('<script>');
  });
  it('hides an empty evidence section', () => {
    const wrapper = mount(AuditEvidence, { global: { plugins: [i18n] } });
    expect(wrapper.find('details').exists()).toBe(false);
  });
});
