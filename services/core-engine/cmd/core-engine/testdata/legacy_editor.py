"""旧版后台的功能编辑器：6.9.18 起由 7 个标签改成一页折叠区块。这里只负责展开区块，断言留在各脚本里。"""


def section(page, name):
    """展开 name 区块（连同它外层的区块），返回这个区块。"""
    block = page.locator("#featureDialog details").filter(has=page.locator(":scope > summary", has_text=name)).last
    block.wait_for(state="attached")
    block.evaluate("""el => { for (let n = el; n; n = n.parentElement) if (n.tagName === 'DETAILS' && !n.open) n.open = true }""")
    return block
